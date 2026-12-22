import {
	api,
	ApiError,
	AuthExpiredError,
	clearCache,
	onAuthExpired,
	OfflineError,
	type Me,
	type ProfileUpdate
} from './api/client';
import { applyAppearance } from './appearance';
import { isLocale, setLocalePreference } from './i18n/index.svelte';
import { clearLocalData } from './lists/db';
import { listSync } from './lists/sync.svelte';

const CACHE_KEY = 'familyhub.me';

export type SessionStatus = 'loading' | 'ready' | 'offline' | 'expired' | 'notInvited' | 'error';

function readCachedMe(): Me | null {
	try {
		const raw = localStorage.getItem(CACHE_KEY);
		return raw ? (JSON.parse(raw) as Me) : null;
	} catch {
		return null;
	}
}

function writeCachedMe(me: Me | null): void {
	try {
		if (me) localStorage.setItem(CACHE_KEY, JSON.stringify(me));
		else localStorage.removeItem(CACHE_KEY);
	} catch {
		// Ignore quota or private-mode errors; the cache is only a convenience.
	}
}

class Session {
	me = $state<Me | null>(null);
	status = $state<SessionStatus>('loading');
	/** Email Access signed in with, when it has no invitation. */
	uninvitedEmail = $state('');

	constructor() {
		onAuthExpired(() => (this.status = 'expired'));
		listSync.onIdentity = (me) => {
			this.apply(me);
			this.status = 'ready';
		};
		// The browser says when the phone is back online, not when the server is.
		listSync.onAnswer = () => {
			if (this.status === 'offline' || this.status === 'error') void this.load();
		};
	}

	async load(): Promise<void> {
		this.me ??= readCachedMe();
		this.status = 'loading';
		try {
			this.apply(await api.getMe());
			this.status = 'ready';
		} catch (error) {
			if (error instanceof AuthExpiredError) return;
			if (error instanceof ApiError && error.code === 'not_invited') {
				// A different identity than the cached one: drop everything cached for it.
				this.me = null;
				writeCachedMe(null);
				clearCache();
				listSync.stop();
				void clearLocalData();
				this.uninvitedEmail = /(\S+@\S+)$/.exec(error.message)?.[1] ?? '';
				this.status = 'notInvited';
				return;
			}
			this.status = error instanceof OfflineError ? 'offline' : 'error';
		}
	}

	async update(update: ProfileUpdate): Promise<void> {
		this.apply(await api.updateMe(update));
	}

	private apply(me: Me): void {
		if (this.me && this.me.id !== me.id) {
			clearCache();
			listSync.stop();
			void clearLocalData();
		}
		this.me = me;
		listSync.confirm(me.id);
		writeCachedMe(me);
		// The server-side preference wins so the language follows the user across devices.
		setLocalePreference(isLocale(me.locale) ? me.locale : null);
		applyAppearance(me.theme, me.accent);
	}
}

export const session = new Session();
