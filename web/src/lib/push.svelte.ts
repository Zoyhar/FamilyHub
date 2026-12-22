import { api } from './api/client';
import { deviceZone } from './calendar/time';
import { pwa } from './pwa.svelte';

/**
 * `on` means the server has confirmed it. `unconfirmed`: it could not, so nothing may arrive.
 * `install`: iPhones only allow notifications once the app is on the Home Screen.
 */
export type PushState = 'loading' | 'on' | 'unconfirmed' | 'off' | 'denied' | 'install' | 'unsupported';

const KEY = 'familyhub.push';
const WORKER_TIMEOUT_MS = 10_000;

/** The page's service worker; `ready` alone would wait for ever when its installation failed. */
function worker(): Promise<ServiceWorkerRegistration> {
	return new Promise((resolve, reject) => {
		const timer = setTimeout(() => reject(new Error('no service worker')), WORKER_TIMEOUT_MS);
		pwa.registration?.catch(reject);
		void navigator.serviceWorker.ready.then((r) => (clearTimeout(timer), resolve(r)));
	});
}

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
		if (Notification.permission !== 'granted') {
			this.state = 'off';
			return;
		}
		try {
			const registration = await worker();
			const subscription = await registration.pushManager.getSubscription();
			if (!subscription && !wanted()) {
				this.state = 'off';
				return;
			}
			// Browsers drop subscriptions at times: renew one the user had turned on.
			await this.save(subscription ?? (await this.subscribe(registration)));
			this.state = 'on';
		} catch (error) {
			this.state = 'unconfirmed';
			console.warn('notifications not confirmed', error);
		}
	}

	/** Must run from a tap: browsers only ask for permission then. */
	async enable(): Promise<void> {
		const permission = await Notification.requestPermission();
		if (permission !== 'granted') {
			this.state = permission === 'denied' ? 'denied' : 'off';
			return;
		}
		await this.save(await this.subscribe(await worker()));
		remember(true);
		this.state = 'on';
	}

	/** Sends a test. When no device takes it, this one gets a new subscription and a second chance. */
	async test(): Promise<number> {
		const registration = await worker();
		const current = await registration.pushManager.getSubscription();
		await this.save(current ?? (await this.subscribe(registration)));
		const { devices } = await api.testPush();
		if (devices > 0) return devices;
		await (await registration.pushManager.getSubscription())?.unsubscribe();
		await this.save(await this.subscribe(registration));
		return (await api.testPush()).devices;
	}

	async disable(): Promise<void> {
		remember(false);
		const registration = await worker();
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
