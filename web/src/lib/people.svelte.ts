import { api, type Person } from './api/client';
import { session } from './session.svelte';

/** People the user knows, for showing names and picking assignees; cached for offline use. */
class People {
	list = $state<Person[]>([]);
	private loading: Promise<void> | null = null;

	load(): Promise<void> {
		this.loading ??= api
			.listPeople()
			.then((list) => {
				this.list = list;
			})
			.catch(() => undefined)
			.finally(() => {
				this.loading = null;
			});
		return this.loading;
	}

	nameOf(id: string | null | undefined): string {
		if (!id) return '';
		if (id === session.me?.id) return session.me.displayName;
		return this.list.find((p) => p.id === id)?.displayName ?? '';
	}

	/** Child profiles the user looks after: they can own a gift list. */
	get guardedChildren(): Person[] {
		return this.list.filter((p) => p.kind === 'managed' && p.canEdit);
	}
}

export const people = new People();
