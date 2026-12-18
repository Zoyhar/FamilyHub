import { api, AuthExpiredError, OfflineError } from '../api/client';
import { viewOf, type ListSnapshot, type Lists, type Mutation } from './apply';
import { localDb, type OutboxEntry } from './db';

export type SyncStatus = 'idle' | 'syncing' | 'offline' | 'error';

const PUSH_DELAY_MS = 400;
const POLL_INTERVAL_MS = 30_000;
const BATCH = 500;

/**
 * Offline-first lists: the UI reads a local view (server snapshots + queued changes), every
 * change goes to a persistent outbox first, and sync pushes the outbox then pulls changed lists.
 */
class ListSync {
	view = $state<Lists>(new Map());
	status = $state<SyncStatus>('idle');
	pending = $state(0);
	rejected = $state(0);
	ready = $state(false);

	private me = '';
	private base: Lists = new Map();
	private outbox: OutboxEntry[] = [];
	private running = false;
	private again = false;
	private pushTimer: ReturnType<typeof setTimeout> | undefined;
	private stopTriggers: (() => void) | undefined;

	/** Loads the local copy, then keeps it in sync while the app is open. */
	async start(me: string): Promise<void> {
		if (this.me === me && this.ready) return;
		this.me = me;
		const [lists, outbox] = await Promise.all([localDb.lists.toArray(), localDb.outbox.orderBy('seq').toArray()]);
		this.base = new Map(lists.map((l) => [l.id, l]));
		this.outbox = outbox;
		this.refresh();
		this.ready = true;
		this.watch();
		void this.sync();
	}

	stop(): void {
		this.stopTriggers?.();
		this.stopTriggers = undefined;
		clearTimeout(this.pushTimer);
		this.ready = false;
		this.me = '';
		this.base = new Map();
		this.outbox = [];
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
				await this.syncOnce();
			} while (this.again || this.outbox.length > 0);
			this.status = 'idle';
		} catch (error) {
			if (error instanceof AuthExpiredError) this.status = 'idle';
			else this.status = error instanceof OfflineError ? 'offline' : 'error';
		} finally {
			this.running = false;
		}
	}

	private async syncOnce(): Promise<void> {
		const sent = this.outbox.slice(0, BATCH);
		const known = [...this.base.values()].map((l) => ({ id: l.id, version: l.version }));
		const res = await api.sync({ known, mutations: sent.map((e) => e.mutation) });

		const lastSeq = sent.length > 0 ? sent[sent.length - 1].seq! : 0;
		await localDb.transaction('rw', localDb.lists, localDb.outbox, async () => {
			if (res.lists.length > 0) await localDb.lists.bulkPut(res.lists);
			if (res.revoked.length > 0) await localDb.lists.bulkDelete(res.revoked);
			if (lastSeq > 0) await localDb.outbox.where('seq').belowOrEqual(lastSeq).delete();
		});
		for (const l of res.lists) this.base.set(l.id, l);
		for (const id of res.revoked) this.base.delete(id);
		this.outbox = this.outbox.filter((e) => e.seq! > lastSeq);
		this.rejected += res.results.filter((r) => r.status === 'rejected').length;
		this.refresh();
	}

	private refresh(): void {
		this.view = viewOf(this.base, this.outbox.map((e) => e.mutation), this.me);
		this.pending = this.outbox.length;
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
