import Dexie, { type EntityTable } from 'dexie';
import type { CalendarMeta } from '../calendar/apply';
import type { CalendarEvent } from '../calendar/occurrences';
import type { ListSnapshot, Mutation } from './apply';

export interface OutboxEntry {
	seq?: number;
	mutation: Mutation;
}

/** Where a photo goes: a list item, or an event (one occurrence of it when recurrenceId is set). */
export type PhotoTarget = { listId: string; itemId: string } | { eventId: string; recurrenceId: string | null };

/** A photo taken on this device, waiting to be sent once its item or event exists on the server. */
export type PendingUpload = PhotoTarget & {
	id: string;
	width: number;
	height: number;
	createdAt: string;
	full: Blob;
	thumb: Blob;
};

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
	calendars!: EntityTable<CalendarMeta, 'id'>;
	events!: EntityTable<CalendarEvent, 'id'>;

	constructor() {
		super('familyhub');
		this.version(1).stores({ lists: 'id', outbox: '++seq' });
		// Snapshots stored before comments and photos existed lack those fields: fetch everything again.
		this.version(2)
			.stores({ lists: 'id', outbox: '++seq', uploads: 'id', thumbs: 'id' })
			.upgrade((tx) => tx.table('lists').clear());
		this.version(3).stores({ calendars: 'id', events: 'id, calendarId' });
		// Events stored before comments, photos and places existed lack those fields: fetch every calendar again.
		this.version(4)
			.stores({ calendars: 'id', events: 'id, calendarId' })
			.upgrade((tx) => Promise.all([tx.table('calendars').clear(), tx.table('events').clear()]));
		// The same for the user's own alarms.
		this.version(5)
			.stores({ calendars: 'id', events: 'id, calendarId' })
			.upgrade((tx) => Promise.all([tx.table('calendars').clear(), tx.table('events').clear()]));
	}
}

export const localDb = new LocalDatabase();

/** Wipes everything stored for the previous account (sign-in as someone else). */
export async function clearLocalData(): Promise<void> {
	const tables = [localDb.lists, localDb.outbox, localDb.uploads, localDb.thumbs, localDb.calendars, localDb.events];
	await localDb.transaction('rw', tables, async () => {
		await Promise.all(tables.map((t) => t.clear()));
	});
}
