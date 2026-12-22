import { api } from './api/client';
import { deviceZone } from './calendar/time';
import { pwa } from './pwa.svelte';

/** `install`: iPhones only allow notifications once the app is on the Home Screen. */
export type PushState = 'loading' | 'on' | 'off' | 'denied' | 'install' | 'unsupported';

const KEY = 'familyhub.push';

function wanted(): boolean {
	try {
		return localStorage.getItem(KEY) === 'on';
	} catch {
		return false;
	}
}

function remember(on: boolean): void {
	try {
		if (on) localStorage.setItem(KEY, 'on');
		else localStorage.removeItem(KEY);
	} catch {
		// Without storage a lost subscription isn't renewed by itself; the settings still show it.
	}
}

function bytes(base64url: string): Uint8Array<ArrayBuffer> {
	return Uint8Array.from(atob(base64url.replaceAll('-', '+').replaceAll('_', '/')), (c) => c.charCodeAt(0));
}

/** Notifications on this device. */
class Push {
	state = $state<PushState>('loading');

	/** At start: finds out where this device stands, and tells the server it is still there, for this user. */
	async refresh(): Promise<void> {
		if (!('serviceWorker' in navigator) || !('PushManager' in window) || !('Notification' in window)) {
			this.state = pwa.ios && !pwa.standalone ? 'install' : 'unsupported';
			return;
		}
		if (Notification.permission === 'denied') {
			this.state = 'denied';
			return;
		}
		const registration = await navigator.serviceWorker.ready;
		const subscription = await registration.pushManager.getSubscription();
		if (Notification.permission !== 'granted' || (!subscription && !wanted())) {
			this.state = 'off';
			return;
		}
		this.state = subscription ? 'on' : 'off';
		try {
			// Browsers drop subscriptions at times: renew one the user had turned on.
			await this.save(subscription ?? (await this.subscribe(registration)));
			this.state = 'on';
		} catch (error) {
			console.warn('notifications not confirmed, trying again at the next start', error);
		}
	}

	/** Must run from a tap: browsers only ask for permission then. */
	async enable(): Promise<void> {
		const permission = await Notification.requestPermission();
		if (permission !== 'granted') {
			this.state = permission === 'denied' ? 'denied' : 'off';
			return;
		}
		await this.save(await this.subscribe(await navigator.serviceWorker.ready));
		remember(true);
		this.state = 'on';
	}

	async disable(): Promise<void> {
		remember(false);
		const registration = await navigator.serviceWorker.ready;
		const subscription = await registration.pushManager.getSubscription();
		if (subscription) {
			// Unsubscribing here is what counts: the server forgets the device by itself if it can't be told now.
			await subscription.unsubscribe();
			await api.removePush(subscription.endpoint).catch(() => undefined);
		}
		this.state = 'off';
	}

	private async subscribe(registration: ServiceWorkerRegistration): Promise<PushSubscription> {
		const options = { userVisibleOnly: true, applicationServerKey: bytes((await api.pushKey()).publicKey) };
		try {
			return await registration.pushManager.subscribe(options);
		} catch (error) {
			// Bound to another server key, e.g. after the server's data was replaced: start over.
			const old = await registration.pushManager.getSubscription();
			if (!old) throw error;
			await old.unsubscribe();
			return registration.pushManager.subscribe(options);
		}
	}

	private async save(subscription: PushSubscription): Promise<void> {
		const { endpoint, keys } = subscription.toJSON();
		await api.savePush({ endpoint: endpoint ?? '', p256dh: keys?.p256dh ?? '', auth: keys?.auth ?? '', timeZone: deviceZone() });
	}
}

export const push = new Push();
