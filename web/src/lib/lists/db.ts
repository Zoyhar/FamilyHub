import Dexie, { type EntityTable } from 'dexie';
import type { ListSnapshot, Mutation } from './apply';

export interface OutboxEntry {
	seq?: number;
	mutation: Mutation;
}

/** Local copy of the server's lists plus the changes not yet acknowledged by it. */
class LocalDatabase extends Dexie {
	lists!: EntityTable<ListSnapshot, 'id'>;
	outbox!: EntityTable<OutboxEntry, 'seq'>;

	constructor() {
		super('familyhub');
		this.version(1).stores({ lists: 'id', outbox: '++seq' });
	}
}

export const localDb = new LocalDatabase();

/** Wipes everything stored for the previous account (sign-in as someone else). */
export async function clearLocalData(): Promise<void> {
	await localDb.transaction('rw', localDb.lists, localDb.outbox, async () => {
		await localDb.lists.clear();
		await localDb.outbox.clear();
	});
}
