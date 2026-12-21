import Dexie, { type EntityTable } from 'dexie';
import type { ListSnapshot, Mutation } from './apply';

export interface OutboxEntry {
	seq?: number;
	mutation: Mutation;
}

/** A photo taken on this device, waiting to be sent once its item exists on the server. */
export interface PendingUpload {
	id: string;
	listId: string;
	itemId: string;
	width: number;
	height: number;
	createdAt: string;
	full: Blob;
	thumb: Blob;
}

export interface CachedThumb {
	id: string;
	blob: Blob;
}

/** Local copy of the server's lists plus the changes not yet acknowledged by it. */
class LocalDatabase extends Dexie {
	lists!: EntityTable<ListSnapshot, 'id'>;
	outbox!: EntityTable<OutboxEntry, 'seq'>;
	uploads!: EntityTable<PendingUpload, 'id'>;
	thumbs!: EntityTable<CachedThumb, 'id'>;

	constructor() {
		super('familyhub');
		this.version(1).stores({ lists: 'id', outbox: '++seq' });
		// Snapshots stored before comments and photos existed lack those fields: fetch everything again.
		this.version(2)
			.stores({ lists: 'id', outbox: '++seq', uploads: 'id', thumbs: 'id' })
			.upgrade((tx) => tx.table('lists').clear());
	}
}

export const localDb = new LocalDatabase();

/** Wipes everything stored for the previous account (sign-in as someone else). */
export async function clearLocalData(): Promise<void> {
	await localDb.transaction('rw', [localDb.lists, localDb.outbox, localDb.uploads, localDb.thumbs], async () => {
		await Promise.all([localDb.lists.clear(), localDb.outbox.clear(), localDb.uploads.clear(), localDb.thumbs.clear()]);
	});
}
