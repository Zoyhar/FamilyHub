const DISMISS_KEY = 'familyhub.installHintDismissed';

class PwaState {
	updateReady = $state(false);
	standalone = $state(false);
	ios = $state(false);
	installHintDismissed = $state(false);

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
