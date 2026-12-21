import { SvelteSet } from 'svelte/reactivity';

const KEY = 'familyhub.hiddenCalendars';

function load(): string[] {
	try {
		return JSON.parse(localStorage.getItem(KEY) ?? '[]') as string[];
	} catch {
		return [];
	}
}

/** Calendars this device doesn't show, remembered across visits. */
class HiddenCalendars {
	ids = new SvelteSet<string>(typeof localStorage === 'undefined' ? [] : load());

	toggle(id: string): void {
		if (this.ids.has(id)) this.ids.delete(id);
		else this.ids.add(id);
		try {
			localStorage.setItem(KEY, JSON.stringify([...this.ids]));
		} catch {
			// Storage may be unavailable (private mode); the choice then lasts for this visit.
		}
	}
}

export const hiddenCalendars = new HiddenCalendars();
