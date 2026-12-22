import type { Place, Principal } from '../api/client';
import type { Mutation } from '../lists/apply';
import { defaultAlarms } from './alarms';
import type { CalendarEvent } from './occurrences';
import { defaultRepeat, fromRule, toRule, type Repeat } from './rules';
import { addMinutes, isWall, minutesBetween, weekday } from './time';

/** What the event form edits; times split into date and time inputs. */
export interface EventValues {
	title: string;
	calendarId: string;
	allDay: boolean;
	startDate: string;
	startTime: string;
	endDate: string;
	endTime: string;
	repeat: Repeat;
	participants: string[];
	location: string;
	place: Place | null;
	notes: string;
	customAudience: boolean;
	audience: Principal[];
	/** The user's own, asked when creating an event; later they are set on its page. */
	alarms: number[];
}

export function newValues(calendarId: string, date: string, me: string): EventValues {
	return {
		title: '',
		calendarId,
		allDay: false,
		startDate: date,
		startTime: '09:00',
		endDate: date,
		endTime: '10:00',
		repeat: defaultRepeat(date),
		participants: [me],
		location: '',
		place: null,
		notes: '',
		customAudience: false,
		audience: [],
		alarms: defaultAlarms(false)
	};
}

/** Form values for an event, or for one occurrence of it when startWall/endWall are given. */
export function valuesOf(e: CalendarEvent, startWall = e.start, endWall = e.end, rule = e.rrule): EventValues {
	return {
		title: e.title,
		calendarId: e.calendarId,
		allDay: e.allDay,
		startDate: startWall.slice(0, 10),
		startTime: e.allDay ? '09:00' : startWall.slice(11),
		endDate: endWall.slice(0, 10),
		endTime: e.allDay ? '10:00' : endWall.slice(11),
		repeat: fromRule(rule, startWall),
		participants: [...e.participants],
		location: e.location,
		place: e.place ? { ...e.place } : null,
		notes: e.notes,
		customAudience: e.customAudience,
		audience: [...e.audience],
		alarms: [...e.alarms]
	};
}

/** The server's limits; date inputs carry them too, so that the browser explains. */
export const MIN_DATE = '1900-01-01';
export const MAX_DATE = '2200-12-31';

export function wallsOf(v: EventValues): { start: string; end: string } {
	return v.allDay
		? { start: v.startDate, end: v.endDate }
		: { start: `${v.startDate}T${v.startTime}`, end: `${v.endDate}T${v.endTime}` };
}

/**
 * Moving the start keeps the event's length, and the weekday of an event repeated on its own day only.
 * `before` holds the start as it was; the end is taken as it is now.
 */
export function moveStart(before: EventValues, after: EventValues): void {
	const day = isWall(before.startDate) && isWall(after.startDate) ? weekday(before.startDate) : null;
	if (day !== null && after.repeat.weekdays.join() === String(day)) after.repeat.weekdays = [weekday(after.startDate)];
	shiftEnd({ ...before, endDate: after.endDate, endTime: after.endTime }, after);
}

function shiftEnd(before: EventValues, after: EventValues): void {
	const old = wallsOf(before);
	if (![old.start, old.end, wallsOf(after).start].every(isWall)) return;
	const length = minutesBetween(old.start, old.end);
	const start = wallsOf(after).start;
	const end = addMinutes(start, length);
	after.endDate = end.slice(0, 10);
	if (!after.allDay) after.endTime = end.slice(11) || after.endTime;
}

export function endsBeforeStart(v: EventValues): boolean {
	const { start, end } = wallsOf(v);
	return isWall(start) && isWall(end) && end < start;
}

/** Whether the server would accept these values; a cleared date input is an empty string. */
export function isValid(v: EventValues): boolean {
	const { start, end } = wallsOf(v);
	const until = !!v.repeat.custom || v.repeat.freq === 'none' || v.repeat.ends !== 'until' || isWall(v.repeat.until);
	return v.title.trim() !== '' && isWall(start) && isWall(end) && end >= start && start >= MIN_DATE && end.slice(0, 10) <= MAX_DATE && until;
}

type Fields = Omit<Mutation, 'id' | 'type' | 'targetId'>;

/** Every field of the form, for creating an event. */
export function allFields(v: EventValues, timeZone: string, repeats = true): Fields {
	const { start, end } = wallsOf(v);
	const fields: Fields = {
		title: v.title.trim(),
		calendarId: v.calendarId,
		start,
		end,
		allDay: v.allDay,
		timeZone,
		participants: v.participants,
		location: v.location.trim(),
		notes: v.notes.trim()
	};
	if (repeats) fields.rrule = toRule(v.repeat, start);
	if (v.place) fields.place = v.place;
	if (v.customAudience) {
		fields.customAudience = true;
		fields.audience = v.audience;
	}
	return fields;
}

/**
 * Only the fields the user changed: each change is merged field by field on the server, so sending
 * untouched values would overwrite what someone else changed meanwhile.
 */
export function changedFields(before: EventValues, after: EventValues, repeats: boolean, canShare: boolean): Fields {
	const out: Fields = {};
	const a = wallsOf(before);
	const b = wallsOf(after);
	if (after.title.trim() !== before.title) out.title = after.title.trim();
	if (after.location.trim() !== before.location) out.location = after.location.trim();
	if (after.notes.trim() !== before.notes) out.notes = after.notes.trim();
	if (JSON.stringify(after.place) !== JSON.stringify(before.place)) {
		if (after.place) out.place = after.place;
		else out.clearPlace = true;
	}
	if (b.start !== a.start || after.allDay !== before.allDay) out.start = b.start;
	if (b.end !== a.end || after.allDay !== before.allDay) out.end = b.end;
	if (after.allDay !== before.allDay) out.allDay = after.allDay;
	if (repeats) {
		const rule = toRule(after.repeat, b.start);
		if (rule !== toRule(before.repeat, a.start) || out.start) out.rrule = rule;
	}
	if ([...after.participants].sort().join() !== [...before.participants].sort().join()) out.participants = after.participants;
	if (canShare) {
		if (after.calendarId !== before.calendarId) out.calendarId = after.calendarId;
		if (after.customAudience !== before.customAudience) out.customAudience = after.customAudience;
		if (after.customAudience && JSON.stringify(after.audience) !== JSON.stringify(before.audience)) out.audience = after.audience;
	}
	return out;
}
