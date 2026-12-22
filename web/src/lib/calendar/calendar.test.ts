import { describe, expect, it } from 'vitest';
import { applyCalendarMutation, type CalendarData } from './apply';
import { alarmChoices, alarmLabel } from './alarms';
import { birthdayEvents } from './birthdays';
import { allFields, changedFields, isValid, newValues, moveStart, valuesOf } from './form';
import { describeRule, mapsUrl } from './format';
import { nextOccurrenceAfter, occurrenceAt, occurrencesBetween, occursAt, type CalendarEvent } from './occurrences';
import { fromRule, nthWeekday, splitRule, toRule } from './rules';
import { addMinutes, instant, isWall, parseWall, wallIn } from './time';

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
		alarms: [],
		...over
	};
}

const brusselsTime = (d: Date) => {
	const w = wallIn(d, zone);
	return `${String(w.h).padStart(2, '0')}:${String(w.min).padStart(2, '0')}`;
};

describe('time zones', () => {
	it('maps wall-clock times to instants in winter and summer', () => {
		// The night summer time starts: 01:30 exists, 02:30 doesn't. In autumn, the second 02:30, like the server.
		expect(instant(parseWall('2027-03-28T01:30'), zone).toISOString()).toBe('2027-03-28T00:30:00.000Z');
		expect(instant(parseWall('2027-10-31T02:30'), zone).toISOString()).toBe('2027-10-31T01:30:00.000Z');
		expect(Number.isNaN(instant(parseWall('2027-03-28T02:30'), zone).getTime())).toBe(false);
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
		expect(before).toBe('FREQ=WEEKLY;BYDAY=TU;UNTIL=20270405T235959Z');
		// The form shows the last day and writes it back: the date the new series took over must not return.
		expect(toRule(fromRule(before, '2027-03-16T18:30'), '2027-03-16T19:00')).toBe(before);
		expect(after).toBe('FREQ=WEEKLY;BYDAY=TU;COUNT=7');
		const early = event({ rrule: before });
		const late = event({ id: 'n', rrule: after, start: '2027-04-06T18:30', end: '2027-04-06T19:30' });
		const all = occurrencesBetween([early, late], new Date('2027-03-01T00:00Z'), new Date('2027-12-01T00:00Z'));
		expect(all).toHaveLength(10);
	});
});

describe('isWall', () => {
	it.each(['2028-02-29', '2027-12-31T23:59', '1900-01-01', '0001-01-01'])('accepts %s', (v) => expect(isWall(v)).toBe(true));
	it.each(['', null, undefined, '2027-02-29', '2027-02-30', '2027-13-01', '2027-00-10', '2027-01-00', '2027-1-1', '2027-01-01T24:00', '2027-01-01T10:60', '2027-01-01T7:05', '12027-01-01', '2027-01-01T10:00:00', 'tomorrow'])(
		'refuses %s',
		(v) => expect(isWall(v)).toBe(false)
	);
});

describe('moving the start in the form', () => {
	const v = (over: object) => ({ ...newValues('c', '2026-12-22', 'me'), title: 'x', startTime: '09:00', endTime: '10:00', ...over });
	it('keeps the length, counting the end chosen since', () => {
		const before = v({});
		const after = v({ endTime: '12:00', startTime: '09:30' });
		moveStart(before, after);
		expect([after.endDate, after.endTime]).toEqual(['2026-12-22', '12:30']);
	});
	it('takes the weekday along, unless others were chosen', () => {
		const before = v({});
		const after = v({ startDate: '2027-01-08' });
		moveStart(before, after);
		expect(toRule({ ...after.repeat, freq: 'weekly' }, '2027-01-08T09:00')).toBe('FREQ=WEEKLY;BYDAY=FR');
		const chosen = v({ startDate: '2027-01-08', repeat: { ...before.repeat, weekdays: [1, 3] } });
		moveStart(before, chosen);
		expect(chosen.repeat.weekdays).toEqual([1, 3]);
	});
	it('knows the years the server takes', () => {
		for (const [start, end, ok] of [['1900-01-01', '1900-01-01', true], ['2200-12-31', '2200-12-31', true], ['1899-12-31', '1900-01-01', false], ['2200-12-31', '2201-01-01', false], ['12027-01-01', '12027-01-01', false], ['2027-02-30', '2027-03-01', false]] as const)
			expect(isValid(v({ startDate: start, endDate: end, allDay: true })), start).toBe(ok);
	});
});

describe('optimistic calendar changes', () => {
	const data = (): CalendarData => ({
		calendars: new Map([['c', { id: 'c', name: 'Famille', color: '#3b82f6', ownerId: 'me', audience: [], version: 1, canManage: true, canAddEvents: true }]]),
		events: new Map([['e', event({ rrule: 'FREQ=WEEKLY;BYDAY=TU' })]])
	});
	const m = (type: string, targetId: string, extra = {}) => ({ id: `${type}-${targetId}`, type, targetId, ...extra }) as never;

	it('keeps removed and changed dates when the time changes or the series is split', () => {
		const d = data();
		d.events.get('e')!.exdates = ['2027-03-23T18:30', '2027-04-13T18:30'];
		applyCalendarMutation(d, m('createEvent', 'o', { recurrenceOf: 'e', recurrenceId: '2027-04-20T18:30', title: 'Exam', start: '2027-04-20T18:30', end: '2027-04-20T19:30' }), 'me');
		applyCalendarMutation(d, m('updateEvent', 'e', { start: '2027-03-16T18:45', end: '2027-03-16T19:45' }), 'me');
		expect(d.events.get('e')!.exdates).toEqual(['2027-03-23T18:45', '2027-04-13T18:45']);
		expect(d.events.get('o')).toMatchObject({ recurrenceId: '2027-04-20T18:45', start: '2027-04-20T18:45', end: '2027-04-20T19:45' });
		applyCalendarMutation(d, m('updateEvent', 'e', { rrule: 'FREQ=WEEKLY;BYDAY=TU;UNTIL=20270329T235959Z' }), 'me');
		applyCalendarMutation(d, m('createEvent', 'n', { calendarId: 'c', continuesEvent: 'e', title: 'Judo', start: '2027-03-30T19:00', end: '2027-03-30T20:00', rrule: 'FREQ=WEEKLY;BYDAY=TU' }), 'me');
		expect(d.events.get('n')!.exdates).toEqual(['2027-04-13T19:00']);
		expect(d.events.get('o')).toMatchObject({ recurrenceOf: 'n', recurrenceId: '2027-04-20T19:00', start: '2027-04-20T19:00' });
	});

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

	it('keeps alarms with the series, its changed occurrences and its second half', () => {
		const d = data();
		applyCalendarMutation(d, m('createEvent', 'o', { recurrenceOf: 'e', recurrenceId: '2027-03-23T18:30', title: 'Moved', start: '2027-03-24T10:00', end: '2027-03-24T11:00' }), 'me');
		applyCalendarMutation(d, m('setAlarms', 'o', { alarms: [30] }), 'me');
		expect([d.events.get('e')!.alarms, d.events.get('o')!.alarms]).toEqual([[30], [30]]);
		applyCalendarMutation(d, m('createEvent', 'n', { calendarId: 'c', continuesEvent: 'e', title: 'Judo', start: '2027-03-30T17:00', end: '2027-03-30T18:00' }), 'me');
		expect(d.events.get('n')!.alarms).toEqual([30]);
		applyCalendarMutation(d, m('updateEvent', 'e', { allDay: true, start: '2027-03-16', end: '2027-03-16' }), 'me');
		expect(d.events.get('e')!.alarms).toEqual([360]);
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

describe('values nobody planned for', () => {
	const from = new Date(2027, 2, 1);
	const to = new Date(2027, 3, 1);

	it('skips an event it cannot read, and shows the others', () => {
		const events = [event({ id: 'bad', start: 'soon' }), event({ id: 'worse', end: '', rrule: 'FREQ=DAILY' }), event({ id: 'good' })];
		expect(occurrencesBetween(events, from, to).map((o) => o.event.id)).toEqual(['good']);
		expect(nextOccurrenceAfter(events, from)).toEqual(occurrenceAt(event({}), null).start);
	});

	it('shows events in a time zone the phone does not know', () => {
		expect(occurrencesBetween([event({ timeZone: 'Mars/Olympus' })], from, to)).toHaveLength(1);
	});

	it('always finds an occurrence to open', () => {
		const mondays = event({ rrule: 'FREQ=WEEKLY;BYDAY=MO' }); // starts on a Tuesday
		expect(occurrenceAt(mondays, null)).toMatchObject({ startWall: '2027-03-22T18:30', recurrenceId: '2027-03-22T18:30' });
		expect(occurrenceAt(mondays, '2027-03-29T18:30').startWall).toBe('2027-03-29T18:30');
		expect(occurrenceAt(mondays, 'never').startWall).toBe('2027-03-22T18:30');
		expect(occurrenceAt(event({ rrule: 'FREQ=WEEKLY', exdates: ['2027-03-16T18:30'] }), null).startWall).toBe('2027-03-23T18:30');
		expect(occurrenceAt(event({ rrule: 'FREQ=DAILY;COUNT=1', exdates: ['2027-03-16T18:30'] }), null).startWall).toBe('2027-03-16T18:30');
		expect(occurrenceAt(event({}), '2030-01-01T10:00')).toMatchObject({ startWall: '2027-03-16T18:30', recurrenceId: null });
	});

	it('survives every combination of cleared inputs, and never calls a broken one valid', () => {
		const repeats = [
			{ freq: 'weekly', ends: 'never' },
			{ freq: 'weekly', ends: 'until', until: '' },
			{ freq: 'monthly', monthly: 'weekday', ends: 'until', until: '2027-12-31' },
			{ freq: 'daily', ends: 'count', count: NaN, interval: NaN },
			{ freq: 'yearly', ends: 'count', count: null, interval: undefined }
		] as unknown as Partial<ReturnType<typeof newValues>['repeat']>[];
		for (const startDate of ['', '2027-03-16'])
			for (const startTime of ['', '18:30'])
				for (const endDate of ['', '2027-03-16'])
					for (const endTime of ['', '19:30'])
						for (const allDay of [false, true])
							for (const repeat of repeats) {
								const base = newValues('c', '2027-03-16', 'me');
								const v = { ...base, title: 'x', startDate, startTime, endDate, endTime, allDay, repeat: { ...base.repeat, ...repeat } };
								moveStart(base, structuredClone(v));
								if (!isValid(v)) continue;
								changedFields(base, v, true, true);
								const f = allFields(v, zone);
								const e = event({ start: f.start, end: f.end, allDay, rrule: f.rrule });
								expect(occurrencesBetween([e], from, to).length, JSON.stringify(f)).toBeGreaterThan(0);
								expect(describeRule(f.rrule!, f.start!)).not.toContain('NaN');
							}
	});

	it.each(['', 'UNTIL=T235959Z', 'FREQ=WEEKLY;UNTIL=T235959Z', 'FREQ=WEEKLY;BYDAY=XX', 'FREQ=MONTHLY;BYDAY=5FR', 'nonsense'])(
		'describes the rule %j without failing',
		(rule) => expect(typeof describeRule(rule, '2027-03-16T18:30')).toBe('string')
	);
});

describe('alarms', () => {
	it.each([
		[0, false, 'When it starts'],
		[10, false, '10 minutes before'],
		[90, false, '90 minutes before'],
		[120, false, '2 hours before'],
		[1440, false, '1 day before'],
		[10080, false, '1 week before'],
		[-540, true, 'On the day at 09:00'],
		[0, true, 'On the day at 00:00'],
		[360, true, 'The day before at 18:00'],
		[2 * 1440 - 540, true, '2 days before at 09:00']
	])('%i minutes, all-day %s: %s', (minutes, allDay, label) => expect(alarmLabel(minutes, allDay)).toBe(label));

	it('offers what is already set next to the usual choices', () => {
		expect(alarmChoices([45, 60], false)).toEqual([0, 10, 30, 45, 60, 120, 1440, 10080]);
	});
});
