import {
	api,
	AuthExpiredError,
	onAuthExpired,
	OfflineError,
	type Me,
	type MeUpdate
} from './api/client';
import { isLocale, setLocalePreference } from './i18n/index.svelte';

const CACHE_KEY = 'familyhub.me';

export type SessionStatus = 'loading' | 'ready' | 'offline' | 'expired' | 'error';

function readCachedMe(): Me | null {
	try {
		const raw = localStorage.getItem(CACHE_KEY);
		return raw ? (JSON.parse(raw) as Me) : null;
	} catch {
		return null;
	}
}

function writeCachedMe(me: Me): void {
	try {
		localStorage.setItem(CACHE_KEY, JSON.stringify(me));
	} catch {
		// Ignore quota or private-mode errors; the cache is only a convenience.
	}
}

class Session {
	me = $state<Me | null>(null);
	status = $state<SessionStatus>('loading');

	constructor() {
		onAuthExpired(() => (this.status = 'expired'));
	}

	async load(): Promise<void> {
		this.me ??= readCachedMe();
		this.status = 'loading';
		try {
			this.apply(await api.getMe());
			this.status = 'ready';
		} catch (error) {
			if (error instanceof AuthExpiredError) return;
			this.status = error instanceof OfflineError ? 'offline' : 'error';
		}
	}

	async update(update: MeUpdate): Promise<void> {
		this.apply(await api.updateMe(update));
	}

	private apply(me: Me): void {
		this.me = me;
		writeCachedMe(me);
		// The server-side preference wins so the language follows the user across devices.
		setLocalePreference(isLocale(me.locale) ? me.locale : null);
	}
}

export const session = new Session();
