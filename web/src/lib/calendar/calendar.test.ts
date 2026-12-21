import { describe, expect, it } from 'vitest';
import { applyCalendarMutation, type CalendarData } from './apply';
import { birthdayEvents } from './birthdays';
import { changedFields, newValues, valuesOf } from './form';
import { mapsUrl } from './format';
import { nextOccurrenceAfter, occurrencesBetween, occursAt, type CalendarEvent } from './occurrences';
import { fromRule, nthWeekday, splitRule, toRule } from './rules';
import { addMinutes, instant, parseWall, wallIn } from './time';

const zone = 'Europe/Brussels';

function event(over: Partial<CalendarEvent>): CalendarEvent {
	return {
		id: 'e',
		calendarId: 'c',
		title: 'Judo',
		notes: '',
		location: '',
		start: '2027-03-16T18:30',
		end: '2027-03-16T19:30',
		allDay: false,
		timeZone: zone,
		rrule: null,
		exdates: [],
		recurrenceOf: null,
		recurrenceId: null,
		participants: [],
		customAudience: false,
		audience: [],
		createdBy: 'me',
		updatedAt: '',
		canDelete: true,
		canShare: true,
		comments: [],
		photos: [],
		...over
	};
}

const brusselsTime = (d: Date) => {
	const w = wallIn(d, zone);
	return `${String(w.h).padStart(2, '0')}:${String(w.min).padStart(2, '0')}`;
};

describe('time zones', () => {
	it('maps wall-clock times to instants in winter and summer', () => {
		expect(instant(parseWall('2027-01-10T12:00'), zone).toISOString()).toBe('2027-01-10T11:00:00.000Z');
		expect(instant(parseWall('2027-07-10T12:00'), zone).toISOString()).toBe('2027-07-10T10:00:00.000Z');
	});

	it('does wall-clock arithmetic without daylight saving effects', () => {
		expect(addMinutes('2027-03-27T23:30', 60)).toBe('2027-03-28T00:30');
		expect(addMinutes('2027-03-01', 24 * 60)).toBe('2027-03-02');
	});
});

describe('occurrences', () => {
	// The M3 exit criterion, on the phone: a weekly 18:30 stays at 18:30 across both changes.
	it('keeps a weekly event at its local time across daylight saving', () => {
		const e = event({ rrule: 'FREQ=WEEKLY;BYDAY=TU' });
		const occ = occurrencesBetween([e], new Date('2027-03-01T00:00Z'), new Date('2027-11-10T00:00Z'));
		expect(occ).toHaveLength(35);
		expect(new Set(occ.map((o) => brusselsTime(o.start)))).toEqual(new Set(['18:30']));
		const offsets = new Set(occ.map((o) => o.start.getUTCHours()));
		expect(offsets).toEqual(new Set([16, 17]));
	});

	it('applies removed and changed occurrences', () => {
		const series = event({ rrule: 'FREQ=WEEKLY;BYDAY=TU;COUNT=4', exdates: ['2027-03-30T18:30'] });
		const moved = event({ id: 'm', recurrenceOf: 'e', recurrenceId: '2027-03-23T18:30', start: '2027-03-24T10:00', end: '2027-03-24T11:00' });
		const occ = occurrencesBetween([series, moved], new Date('2027-03-01T00:00Z'), new Date('2027-05-01T00:00Z'));
		expect(occ.map((o) => o.startWall)).toEqual(['2027-03-16T18:30', '2027-03-24T10:00', '2027-04-06T18:30']);
		expect(occ[1]).toMatchObject({ seriesId: 'e', recurrenceId: '2027-03-23T18:30' });
	});

	it('spans all-day events over their last day', () => {
		const e = event({ allDay: true, start: '2027-02-01', end: '2027-02-03' });
		const [o] = occurrencesBetween([e], new Date(2027, 1, 3, 12), new Date(2027, 1, 3, 13));
		expect(o.endWall).toBe('2027-02-03');
		expect(o.end.getTime() - o.start.getTime()).toBe(3 * 86_400_000);
	});

	it('finds the next occurrence after a date', () => {
		const from = new Date('2027-04-01T00:00Z');
		expect(nextOccurrenceAfter([event({})], from)).toBeNull();
		const later = event({ id: 'l', start: '2028-06-01T10:00', end: '2028-06-01T11:00' });
		expect(nextOccurrenceAfter([event({}), later], from)?.toISOString()).toBe('2028-06-01T08:00:00.000Z');
		const weekly = event({ rrule: 'FREQ=WEEKLY;BYDAY=TU', exdates: ['2027-04-06T18:30'] });
		expect(nextOccurrenceAfter([weekly], from)?.toISOString()).toBe('2027-04-13T16:30:00.000Z');
		const ended = event({ rrule: 'FREQ=WEEKLY;BYDAY=TU;COUNT=3' });
		expect(nextOccurrenceAfter([ended], from)).toBeNull();
	});

	it('knows its occurrences', () => {
		const e = event({ rrule: 'FREQ=MONTHLY;BYDAY=2TU', start: '2027-01-12T09:00', end: '2027-01-12T10:00' });
		expect(occursAt(e, '2027-02-09T09:00')).toBe(true);
		expect(occursAt(e, '2027-02-16T09:00')).toBe(false);
	});
});

describe('repeat rules', () => {
	it('round-trips the form options', () => {
		const start = '2027-01-12T09:00';
		for (const rule of ['FREQ=DAILY', 'FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,WE', 'FREQ=MONTHLY;BYDAY=2TU', 'FREQ=YEARLY;COUNT=5', 'FREQ=MONTHLY;UNTIL=20271231T235959Z']) {
			expect(toRule(fromRule(rule, start), start)).toBe(rule);
		}
		expect(fromRule('FREQ=MONTHLY;BYSETPOS=-1;BYDAY=MO,TU', start).custom).toBeTruthy();
	});

	it('uses "last" for a fifth weekday', () => {
		expect(nthWeekday('2027-03-30')).toBe(-1);
		expect(nthWeekday('2027-03-09')).toBe(2);
	});

	it('splits a series for "this and following"', () => {
		const { before, after } = splitRule('FREQ=WEEKLY;BYDAY=TU;COUNT=10', '2027-03-16T18:30', '2027-04-06T18:30');
		expect(before).toBe('FREQ=WEEKLY;BYDAY=TU;UNTIL=20270406T182900Z');
		expect(after).toBe('FREQ=WEEKLY;BYDAY=TU;COUNT=7');
		const early = event({ rrule: before });
		const late = event({ id: 'n', rrule: after, start: '2027-04-06T18:30', end: '2027-04-06T19:30' });
		const all = occurrencesBetween([early, late], new Date('2027-03-01T00:00Z'), new Date('2027-12-01T00:00Z'));
		expect(all).toHaveLength(10);
	});
});

describe('optimistic calendar changes', () => {
	const data = (): CalendarData => ({
		calendars: new Map([['c', { id: 'c', name: 'Famille', color: '#3b82f6', ownerId: 'me', audience: [], version: 1, canManage: true, canAddEvents: true }]]),
		events: new Map([['e', event({ rrule: 'FREQ=WEEKLY;BYDAY=TU' })]])
	});
	const m = (type: string, targetId: string, extra = {}) => ({ id: `${type}-${targetId}`, type, targetId, ...extra }) as never;

	it('changes and removes single occurrences', () => {
		const d = data();
		applyCalendarMutation(d, m('createEvent', 'o', { recurrenceOf: 'e', recurrenceId: '2027-03-23T18:30', title: 'Later', start: '2027-03-23T19:00', end: '2027-03-23T20:00' }), 'me');
		expect(d.events.get('o')).toMatchObject({ calendarId: 'c', recurrenceOf: 'e', canShare: false, rrule: null });
		applyCalendarMutation(d, m('excludeOccurrence', 'e', { recurrenceId: '2027-03-23T18:30' }), 'me');
		expect(d.events.has('o')).toBe(false);
		expect(d.events.get('e')?.exdates).toEqual(['2027-03-23T18:30']);
	});

	it('adds, edits and deletes comments of one occurrence, and drops them with it', () => {
		const d = data();
		applyCalendarMutation(d, m('addComment', 'k', { eventId: 'e', recurrenceId: '2027-03-23T18:30', text: ' Kimono ' }), 'me');
		expect(d.events.get('e')!.comments).toMatchObject([{ id: 'k', recurrenceId: '2027-03-23T18:30', text: 'Kimono', authorId: 'me' }]);
		applyCalendarMutation(d, m('editComment', 'k', { text: 'Kimono!' }), 'me');
		expect(d.events.get('e')!.comments[0].text).toBe('Kimono!');
		applyCalendarMutation(d, m('excludeOccurrence', 'e', { recurrenceId: '2027-03-23T18:30' }), 'me');
		expect(d.events.get('e')!.comments).toEqual([]);
	});

	it('deletes a calendar with its events', () => {
		const d = data();
		applyCalendarMutation(d, m('deleteCalendar', 'c'), 'me');
		expect(d.events.size).toBe(0);
	});

	it('ignores list mutations', () => {
		expect(applyCalendarMutation(data(), m('createItem', 'x'), 'me')).toBe(false);
	});
});

describe('birthdays', () => {
	const title = (id: string, age: number) => `${id} ${age}`;

	it('makes one event per year from the birth year, with the age', () => {
		const events = birthdayEvents([{ personId: 'ana', birthdate: '2019-06-02' }], 2018, 2021, title);
		expect(events.map((e) => [e.start, e.title])).toEqual([
			['2019-06-02', 'ana 0'],
			['2020-06-02', 'ana 1'],
			['2021-06-02', 'ana 2']
		]);
		expect(occurrencesBetween(events, new Date(2020, 5, 1), new Date(2020, 5, 30)).map((o) => o.startWall)).toEqual(['2020-06-02']);
	});

	it('moves February 29 to the 28th outside leap years', () => {
		const starts = birthdayEvents([{ personId: 'leo', birthdate: '2000-02-29' }], 2027, 2028, title).map((e) => e.start);
		expect(starts).toEqual(['2027-02-28', '2028-02-29']);
	});
});

describe('places', () => {
	it('links Google places by id and others by coordinates', () => {
		expect(mapsUrl({ id: 'google:ChIJ1', address: 'Av. Edison 1, Wavre', lat: 50.7, lng: 4.6 })).toBe(
			'https://www.google.com/maps/search/?api=1&query=Av.+Edison+1%2C+Wavre&query_place_id=ChIJ1'
		);
		expect(mapsUrl({ id: 'osm:W12', address: 'x', lat: 50.7, lng: 4.6 })).toBe('https://www.google.com/maps/search/?api=1&query=50.7%2C4.6');
	});

	it('sends a changed place, or clears it', () => {
		const place = { id: 'osm:W12', address: 'Rue 1', lat: 1, lng: 2 };
		const before = valuesOf(event({ location: 'Hall', place }));
		expect(changedFields(before, { ...before, notes: 'x' }, false, true)).toEqual({ notes: 'x' });
		expect(changedFields(before, { ...before, location: 'Home', place: null }, false, true)).toEqual({ location: 'Home', clearPlace: true });
		const fresh = newValues('c', '2027-01-01', 'me');
		expect(changedFields(fresh, { ...fresh, place }, false, true)).toEqual({ place });
	});
});

