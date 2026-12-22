import { SvelteMap, SvelteSet } from 'svelte/reactivity';
import { api, ApiError, AuthExpiredError, OfflineError, type Me, type SyncResponse } from '../api/client';
import { applyCalendarMutation, cloneCalendarData, type CalendarData } from '../calendar/apply';
import { viewOf, type ListSnapshot, type Lists, type Mutation } from './apply';
import { localDb, type OutboxEntry, type PendingUpload, type PhotoTarget } from './db';
import type { PreparedPhoto } from './images';

export type SyncStatus = 'idle' | 'syncing' | 'offline' | 'error';

const PUSH_DELAY_MS = 400;
const POLL_INTERVAL_MS = 30_000;
const BATCH = 500;
const THUMB_FETCHES = 3;

/**
 * Offline-first lists: the UI reads a local view (server snapshots + queued changes), every
 * change goes to a persistent outbox first, and sync pushes the outbox then pulls changed lists.
 */
class ListSync {
	view = $state<Lists>(new Map());
	calendar = $state<CalendarData>({ calendars: new Map(), events: new Map() });
	status = $state<SyncStatus>('idle');
	pending = $state(0);
	rejected = $state(0);
	/** The latest reason the server gave for refusing a change. */
	rejectedCode = $state('');
	/** What this device knows can be shown. */
	ready = $state(false);
	/** Whether something missing here is really missing, rather than still on its way. */
	get settled(): boolean {
		return this.ready && this.status !== 'syncing';
	}
	/** Told who is signed in when a sync had to ask, and whenever the server answered. */
	onIdentity: ((me: Me) => void) | undefined;
	onAnswer: (() => void) | undefined;
	/** Object URLs of thumbnails, from this device's uploads or the local cache. */
	thumbs = new SvelteMap<string, string>();
	/** Photos taken on this device and not yet on the server. */
	unsent = new SvelteSet<string>();

	private me = '';
	/** The person the server says is signed in: changes made by someone else must not go out in their name. */
	private confirmed = '';
	private sending = '';
	private unwanted = new Set<string>();
	private base: Lists = new Map();
	private calendarBase: CalendarData = { calendars: new Map(), events: new Map() };
	private outbox: OutboxEntry[] = [];
	private uploads: PendingUpload[] = [];
	private batch = BATCH;
	private starting: Promise<void> | undefined;
	private running = false;
	private fetchingThumbs = false;
	private again = false;
	private pushTimer: ReturnType<typeof setTimeout> | undefined;
	private stopTriggers: (() => void) | undefined;

	confirm(me: string): void {
		this.confirmed = me;
	}

	/** Loads the local copy, then keeps it in sync while the app is open. */
	start(me: string): Promise<void> {
		if (this.me !== me || !this.starting) {
			this.me = me;
			this.starting = this.load(me);
		}
		return this.starting;
	}

	private async load(me: string): Promise<void> {
		try {
			await this.readLocal();
			this.refresh();
		} catch (error) {
			// An unreadable copy must not blank the app: fetch everything again. Unsent changes stay.
			console.warn('the local copy is unusable, starting over', error);
			this.base = new Map();
			this.calendarBase = { calendars: new Map(), events: new Map() };
			try {
				await Promise.all([localDb.lists.clear(), localDb.calendars.clear(), localDb.events.clear()]);
			} catch {
				// No usable storage at all: the first sync fails too and says so.
			}
			this.refresh();
		}
		if (this.me !== me) return; // signed out, or in as someone else, meanwhile
		// On a new device there is nothing to show yet, which is not the same as having nothing.
		const empty = this.base.size === 0 && this.calendarBase.calendars.size === 0 && this.outbox.length === 0;
		this.ready = !empty;
		this.watch();
		void this.fetchThumbs(); // cached thumbnails show even if the first sync fails offline
		void this.sync().then(() => {
			if (this.me === me) this.ready = true;
		});
	}

	private async readLocal(): Promise<void> {
		const [lists, outbox, uploads, calendars, events] = await Promise.all([
			localDb.lists.toArray(),
			localDb.outbox.orderBy('seq').toArray(),
			localDb.uploads.toArray(),
			localDb.calendars.toArray(),
			localDb.events.toArray()
		]);
		// Unsent changes first: they exist nowhere else.
		this.outbox = outbox;
		this.uploads = uploads.sort((a, b) => a.createdAt.localeCompare(b.createdAt));
		for (const u of uploads) this.thumbs.set(u.id, URL.createObjectURL(u.thumb));
		this.base = new Map(lists.map((l) => [l.id, l]));
		this.calendarBase = { calendars: new Map(calendars.map((c) => [c.id, c])), events: new Map(events.map((e) => [e.id, e])) };
	}

	stop(): void {
		this.stopTriggers?.();
		this.stopTriggers = undefined;
		clearTimeout(this.pushTimer);
		this.ready = false;
		this.starting = undefined;
		this.me = '';
		this.confirmed = '';
		this.base = new Map();
		this.calendarBase = { calendars: new Map(), events: new Map() };
		this.outbox = [];
		this.uploads = [];
		for (const url of this.thumbs.values()) URL.revokeObjectURL(url);
		this.thumbs.clear();
		this.refresh();
	}

	/** Records a change locally (works offline) and schedules a push. */
	async mutate(...mutations: Omit<Mutation, 'id'>[]): Promise<void> {
		// Callers may pass reactive proxies, which IndexedDB cannot clone.
		const entries: OutboxEntry[] = mutations.map((m) => ({
			mutation: { ...$state.snapshot(m), id: crypto.randomUUID() } as Mutation
		}));
		await localDb.outbox.bulkAdd(entries);
		this.outbox = await localDb.outbox.orderBy('seq').toArray();
		this.refresh();
		clearTimeout(this.pushTimer);
		this.pushTimer = setTimeout(() => void this.sync(), PUSH_DELAY_MS);
	}

	/** Keeps a photo on this device and sends it once its item or event has reached the server. */
	async addPhoto(target: PhotoTarget, photo: PreparedPhoto): Promise<void> {
		const upload: PendingUpload = {
			...target,
			id: crypto.randomUUID(),
			width: photo.width,
			height: photo.height,
			createdAt: new Date().toISOString(),
			full: photo.full,
			thumb: photo.thumb
		};
		await localDb.uploads.add(upload);
		this.uploads.push(upload);
		this.thumbs.set(upload.id, URL.createObjectURL(upload.thumb));
		this.refresh();
		clearTimeout(this.pushTimer);
		this.pushTimer = setTimeout(() => void this.sync(), PUSH_DELAY_MS);
	}

	async deletePhoto(id: string): Promise<void> {
		if (this.uploads.some((u) => u.id === id)) {
			await localDb.uploads.delete(id);
			this.uploads = this.uploads.filter((u) => u.id !== id);
			if (this.sending === id) this.unwanted.add(id); // on its way: deleted once it has arrived
			this.forgetThumb(id);
			this.refresh();
			return;
		}
		await this.mutate({ type: 'deletePhoto', targetId: id });
	}

	async sync(): Promise<void> {
		if (!this.me) return;
		if (this.running) {
			this.again = true;
			return;
		}
		this.running = true;
		this.status = 'syncing';
		try {
			do {
				this.again = false;
				if (!(await this.identified())) return;
				await this.syncOnce();
				this.onAnswer?.();
				// Photos go after the changes that create their items; each one changes a list, so pull again.
				if (this.outbox.length === 0 && this.uploads.length > 0) {
					await this.uploadNext();
					this.again = true;
				}
			} while (this.again || this.outbox.length > 0);
			this.status = 'idle';
			void this.fetchThumbs();
		} catch (error) {
			if (error instanceof AuthExpiredError) this.status = 'idle';
			else this.status = error instanceof OfflineError ? 'offline' : 'error';
		} finally {
			this.running = false;
		}
	}

	private async identified(): Promise<boolean> {
		if (this.confirmed !== this.me) {
			const who = await api.getMe();
			this.onIdentity?.(who); // starts over when it is someone else
			if (who.id === this.me) this.confirmed = who.id;
		}
		return this.me !== '' && this.confirmed === this.me;
	}

	private async syncOnce(): Promise<void> {
		const sent = this.outbox.slice(0, this.batch);
		const known = [...this.base.values()].map((l) => ({ id: l.id, version: l.version }));
		const calendars = [...this.calendarBase.calendars.values()].map((c) => ({ id: c.id, version: c.version }));
		let res: SyncResponse;
		try {
			res = await api.sync({ known, calendars, mutations: sent.map((e) => e.mutation) });
			this.batch = BATCH;
		} catch (error) {
			const refused = error instanceof ApiError && (error.status === 400 || error.status === 413);
			if (!refused || sent.length === 0) throw error;
			if (sent.length === 1) {
				await api.sync({ known, calendars, mutations: [] }); // throws if the change isn't what is refused
				await this.dropChange(sent[0].seq!);
			}
			this.batch = Math.ceil(sent.length / 2);
			this.again = true;
			return;
		}

		// Per calendar: replace everything after a full send, else merge the changes and drop
		// the events no longer listed as visible.
		const cb = this.calendarBase;
		const putEvents = res.calendars.flatMap((c) => c.events);
		const dropEvents: string[] = [];
		for (const c of res.calendars) {
			const visible = new Set(c.eventIds);
			for (const e of cb.events.values()) if (e.calendarId === c.id && (c.full || !visible.has(e.id))) dropEvents.push(e.id);
		}
		for (const id of res.revokedCalendars) for (const e of cb.events.values()) if (e.calendarId === id) dropEvents.push(e.id);
		const metas = res.calendars.map(({ full: _f, events: _e, eventIds: _i, ...meta }) => meta);

		const lastSeq = sent.length > 0 ? sent[sent.length - 1].seq! : 0;
		await localDb.transaction('rw', [localDb.lists, localDb.outbox, localDb.calendars, localDb.events], async () => {
			if (res.lists.length > 0) await localDb.lists.bulkPut(res.lists);
			if (res.revoked.length > 0) await localDb.lists.bulkDelete(res.revoked);
			if (dropEvents.length > 0) await localDb.events.bulkDelete(dropEvents);
			if (putEvents.length > 0) await localDb.events.bulkPut(putEvents);
			if (metas.length > 0) await localDb.calendars.bulkPut(metas);
			if (res.revokedCalendars.length > 0) await localDb.calendars.bulkDelete(res.revokedCalendars);
			if (lastSeq > 0) await localDb.outbox.where('seq').belowOrEqual(lastSeq).delete();
		});
		for (const l of res.lists) this.base.set(l.id, l);
		for (const id of res.revoked) this.base.delete(id);
		for (const id of dropEvents) cb.events.delete(id);
		for (const e of putEvents) cb.events.set(e.id, e);
		for (const m of metas) cb.calendars.set(m.id, m);
		for (const id of res.revokedCalendars) cb.calendars.delete(id);
		this.outbox = this.outbox.filter((e) => e.seq! > lastSeq);
		const rejected = res.results.filter((r) => r.status === 'rejected');
		this.rejected += rejected.length;
		this.rejectedCode = rejected.at(-1)?.code ?? this.rejectedCode;
		this.refresh();
	}

	/** Gives up on a change the server can't even read: it would block every later one for good. */
	private async dropChange(seq: number): Promise<void> {
		await localDb.outbox.delete(seq);
		this.outbox = this.outbox.filter((e) => e.seq !== seq);
		this.rejected++;
		this.refresh();
	}

	private async uploadNext(): Promise<void> {
		const u = this.uploads[0];
		const form = new FormData();
		if ('eventId' in u) {
			form.set('eventId', u.eventId);
			if (u.recurrenceId) form.set('recurrenceId', u.recurrenceId);
		} else {
			form.set('itemId', u.itemId);
		}
		form.set('width', String(u.width));
		form.set('height', String(u.height));
		form.set('photo', u.full, 'photo.jpg');
		form.set('thumb', u.thumb, 'thumb.jpg');
		let accepted = true;
		this.sending = u.id;
		try {
			await api.uploadPhoto(u.id, form);
		} catch (error) {
			// The item or event is gone, unshared or the photo refused: retrying won't help.
			// Without a code, the refusal isn't our server's and says nothing about the photo.
			if (!(error instanceof ApiError) || !error.code || error.status >= 500 || error.status === 429) throw error;
			accepted = false;
			this.rejectedCode = error.code;
		} finally {
			this.sending = '';
		}
		if (this.unwanted.delete(u.id)) {
			if (accepted) await this.mutate({ type: 'deletePhoto', targetId: u.id });
			return;
		}
		await localDb.transaction('rw', localDb.uploads, localDb.thumbs, async () => {
			await localDb.uploads.delete(u.id);
			if (accepted) await localDb.thumbs.put({ id: u.id, blob: u.thumb });
		});
		this.uploads = this.uploads.filter((x) => x.id !== u.id);
		if (!accepted) {
			this.rejected++;
			this.forgetThumb(u.id);
		}
		this.refresh();
	}

	/** Loads missing thumbnails from the local cache or the server, and drops those of removed photos. */
	private async fetchThumbs(): Promise<void> {
		if (this.fetchingThumbs) return;
		this.fetchingThumbs = true;
		try {
			const wanted = new Set<string>();
			for (const l of this.view.values()) for (const p of l.photos) wanted.add(p.id);
			for (const e of this.calendar.events.values()) for (const p of e.photos) wanted.add(p.id);
			for (const id of [...this.thumbs.keys()]) if (!wanted.has(id)) this.forgetThumb(id);
			const cachedIds = (await localDb.thumbs.toCollection().primaryKeys()) as string[];
			const stale = cachedIds.filter((id) => !wanted.has(id));
			if (stale.length > 0) await localDb.thumbs.bulkDelete(stale);

			const missing = [...wanted].filter((id) => !this.thumbs.has(id));
			const cached = await localDb.thumbs.bulkGet(missing);
			const toFetch: string[] = [];
			missing.forEach((id, i) => {
				const hit = cached[i];
				if (hit) this.thumbs.set(id, URL.createObjectURL(hit.blob));
				else toFetch.push(id);
			});
			const worker = async () => {
				for (let id = toFetch.shift(); id; id = toFetch.shift()) {
					try {
						const blob = await api.photoThumb(id);
						await localDb.thumbs.put({ id, blob });
						this.thumbs.set(id, URL.createObjectURL(blob));
					} catch (error) {
						if (!(error instanceof ApiError)) return; // offline or signed out: try at the next sync
					}
				}
			};
			await Promise.all(Array.from({ length: THUMB_FETCHES }, worker));
		} finally {
			this.fetchingThumbs = false;
		}
	}

	private forgetThumb(id: string): void {
		const url = this.thumbs.get(id);
		if (url) URL.revokeObjectURL(url);
		this.thumbs.delete(id);
	}

	private refresh(): void {
		const mutations = this.outbox.map((e) => e.mutation);
		const view = viewOf(this.base, mutations, this.me);
		const calendar = cloneCalendarData(this.calendarBase);
		for (const m of mutations) {
			try {
				applyCalendarMutation(calendar, m, this.me);
			} catch (error) {
				console.warn(`change ${m.id} can't be previewed`, error); // still sent: the server decides
			}
		}
		for (const u of this.uploads) {
			const photo = { id: u.id, uploadedBy: this.me, width: u.width, height: u.height, createdAt: u.createdAt };
			if ('eventId' in u) {
				const event = calendar.events.get(u.eventId);
				if (event && !event.photos.some((p) => p.id === u.id)) event.photos.push({ ...photo, recurrenceId: u.recurrenceId });
				continue;
			}
			const list = view.get(u.listId);
			if (!list?.items.some((it) => it.id === u.itemId) || list.photos.some((p) => p.id === u.id)) continue;
			list.photos.push({ ...photo, itemId: u.itemId });
		}
		this.view = view;
		this.calendar = calendar;
		this.unsent.clear();
		for (const u of this.uploads) this.unsent.add(u.id);
		this.pending = this.outbox.length + this.uploads.length;
	}

	private watch(): void {
		this.stopTriggers?.();
		const kick = () => void this.sync();
		const onOffline = () => {
			if (!this.running) this.status = 'offline';
		};
		const onVisible = () => {
			if (document.visibilityState === 'visible') kick();
		};
		window.addEventListener('online', kick);
		window.addEventListener('offline', onOffline);
		document.addEventListener('visibilitychange', onVisible);
		const poll = setInterval(() => {
			if (document.visibilityState === 'visible' && navigator.onLine) kick();
		}, POLL_INTERVAL_MS);
		this.stopTriggers = () => {
			window.removeEventListener('online', kick);
			window.removeEventListener('offline', onOffline);
			document.removeEventListener('visibilitychange', onVisible);
			clearInterval(poll);
		};
	}

	list(id: string): ListSnapshot | undefined {
		return this.view.get(id);
	}
}

export const listSync = new ListSync();
