import { dev } from '$app/env';

const DISMISS_KEY = 'familyhub.installHintDismissed';

class PwaState {
	updateReady = $state(false);
	standalone = $state(false);
	ios = $state(false);
	installHintDismissed = $state(false);
	/** Rejects when the browser refuses the service worker; without one there are no notifications nor offline use. */
	registration: Promise<ServiceWorkerRegistration> | undefined;

	get showIosInstallHint(): boolean {
		return this.ios && !this.standalone && !this.installHintDismissed;
	}

	init(): void {
		this.standalone =
			matchMedia('(display-mode: standalone)').matches ||
			(navigator as Navigator & { standalone?: boolean }).standalone === true;
		this.ios =
			/iPad|iPhone|iPod/.test(navigator.userAgent) ||
			(navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1);
		try {
			this.installHintDismissed = localStorage.getItem(DISMISS_KEY) === '1';
		} catch {
			this.installHintDismissed = false;
		}

		if ('serviceWorker' in navigator) {
			// SvelteKit would register a module worker, which browsers request without cookies: Cloudflare Access
			// then answers with its login page and the worker is never installed. The build is a classic script.
			this.registration = navigator.serviceWorker.register('/service-worker.js', { type: dev ? 'module' : 'classic' });
			this.registration.catch((error: unknown) => console.warn('service worker not installed', error));

			const hadController = navigator.serviceWorker.controller !== null;
			navigator.serviceWorker.addEventListener('controllerchange', () => {
				// The first install also fires controllerchange; only later ones mean a new version.
				if (hadController) this.updateReady = true;
			});
			// Without a controller, screens not opened yet couldn't load offline although they are stored.
			void navigator.serviceWorker.ready.then((registration) => {
				if (!navigator.serviceWorker.controller) registration.active?.postMessage('claim');
			});
		}
	}

	dismissInstallHint(): void {
		this.installHintDismissed = true;
		try {
			localStorage.setItem(DISMISS_KEY, '1');
		} catch {
			// Not persisted; the hint returns next visit.
		}
	}
}

export const pwa = new PwaState();
