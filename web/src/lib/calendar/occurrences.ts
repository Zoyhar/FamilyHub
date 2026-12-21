import { RRule } from 'rrule';
import type { components } from '../api/schema';
import { formatWall, fromFloating, instant, isWall, parseWall, toFloating } from './time';

export type CalendarEvent = components['schemas']['CalendarEvent'];

export interface Occurrence {
	event: CalendarEvent;
	/** The series an occurrence belongs to (the event itself when it doesn't repeat). */
	seriesId: string;
	/** Original start within its series; null for one-off events. */
	recurrenceId: string | null;
	startWall: string;
	endWall: string;
	start: Date;
	end: Date;
	allDay: boolean;
}

const DAY = 86_400_000;

/** All-day dates are not tied to a zone: they start at local midnight wherever the device is. */
function localMidnight(date: string): Date {
	const w = parseWall(date);
	return new Date(w.y, w.m - 1, w.d);
}

function occurrence(e: CalendarEvent, startWall: string, durationMs: number, seriesId: string, recurrenceId: string | null): Occurrence {
	const endWall = formatWall(fromFloating(new Date(toFloating(parseWall(startWall)).getTime() + durationMs)), e.allDay);
	if (e.allDay) {
		const start = localMidnight(startWall);
		const last = localMidnight(endWall);
		return { event: e, seriesId, recurrenceId, startWall, endWall, start, end: new Date(last.getFullYear(), last.getMonth(), last.getDate() + 1), allDay: true };
	}
	return {
		event: e,
		seriesId,
		recurrenceId,
		startWall,
		endWall,
		start: instant(parseWall(startWall), e.timeZone),
		end: instant(parseWall(endWall), e.timeZone),
		allDay: false
	};
}

/** The rule of a series, anchored on floating wall-clock times. */
export function ruleOf(e: CalendarEvent): RRule | null {
	if (!e.rrule) return null;
	try {
		return new RRule({ ...RRule.parseString(e.rrule), dtstart: toFloating(parseWall(e.start)) });
	} catch {
		return null;
	}
}

/** One event that can't be read must not take the whole calendar down with it. */
function eachEvent(events: CalendarEvent[], visit: (e: CalendarEvent) => void): void {
	for (const e of events) {
		try {
			visit(e);
		} catch (error) {
			console.warn(`event ${e.id} can't be shown`, error);
		}
	}
}

/**
 * Every occurrence overlapping [from, to), with exceptions applied: removed dates are skipped and
 * changed occurrences replace the original ones.
 */
export function occurrencesBetween(events: Iterable<CalendarEvent>, from: Date, to: Date): Occurrence[] {
	const all = [...events];
	const changed = new Set(all.filter((e) => e.recurrenceOf).map((e) => `${e.recurrenceOf}|${e.recurrenceId}`));
	const out: Occurrence[] = [];
	const overlaps = (o: Occurrence) => o.start < to && o.end > from;

	eachEvent(all, (e) => {
		const durationMs = toFloating(parseWall(e.end)).getTime() - toFloating(parseWall(e.start)).getTime();
		if (e.recurrenceOf) {
			const o = occurrence(e, e.start, durationMs, e.recurrenceOf, e.recurrenceId);
			if (overlaps(o)) out.push(o);
			return;
		}
		const rule = ruleOf(e);
		if (!rule) {
			const o = occurrence(e, e.start, durationMs, e.id, null);
			if (overlaps(o)) out.push(o);
			return;
		}
		// Floating bounds, widened so zone offsets and the event's length can't hide an overlap.
		const after = new Date(from.getTime() - durationMs - 2 * DAY);
		const before = new Date(to.getTime() + 2 * DAY);
		const exdates = new Set(e.exdates);
		for (const d of rule.between(after, before, true)) {
			const wall = formatWall(fromFloating(d), e.allDay);
			if (exdates.has(wall) || changed.has(`${e.id}|${wall}`)) continue;
			const o = occurrence(e, wall, durationMs, e.id, wall);
			if (overlaps(o)) out.push(o);
		}
	});
	return out.sort((a, b) => a.start.getTime() - b.start.getTime() || Number(b.allDay) - Number(a.allDay));
}

/** Whether a series has an occurrence starting at wall (exceptions ignored). */
export function occursAt(e: CalendarEvent, wall: string): boolean {
	const rule = ruleOf(e);
	if (!rule) return e.start === wall;
	const t = toFloating(parseWall(wall));
	return rule.between(t, t, true).length > 0;
}

/**
 * The occurrence of an event to show for `at` (an original start): that one, else the first one,
 * else the event's own times, so that an existing event can always be opened.
 */
export function occurrenceAt(e: CalendarEvent, at: string | null): Occurrence {
	const wanted = !e.recurrenceOf && isWall(at) ? at : e.start;
	const find = (from: Date, to: Date) => occurrencesBetween([e], from, to);
	const near = toFloating(parseWall(wanted)).getTime();
	const exact = find(new Date(near - 2 * DAY), new Date(near + 2 * DAY)).find((o) => o.startWall === wanted);
	if (exact) return exact;
	const first = nextOccurrenceAfter([e], new Date(toFloating(parseWall(e.start)).getTime() - DAY));
	const found = first && find(first, new Date(first.getTime() + 1))[0];
	const length = toFloating(parseWall(e.end)).getTime() - toFloating(parseWall(e.start)).getTime();
	return found || occurrence(e, e.start, length, e.recurrenceOf ?? e.id, e.recurrenceId ?? (e.rrule ? e.start : null));
}

/**
 * Start of the first occurrence beginning at or after `from` (exceptions applied), or null when
 * nothing is planned after it.
 */
export function nextOccurrenceAfter(events: Iterable<CalendarEvent>, from: Date): Date | null {
	const all = [...events];
	const changed = new Set(all.filter((e) => e.recurrenceOf).map((e) => `${e.recurrenceOf}|${e.recurrenceId}`));
	let next: Date | null = null;
	const consider = (d: Date) => {
		if (d >= from && (!next || d < next)) next = d;
	};
	eachEvent(all, (e) => {
		const rule = e.recurrenceOf ? null : ruleOf(e);
		if (!rule) {
			consider(occurrence(e, e.start, 0, e.id, null).start);
			return;
		}
		// Floating times differ from instants by the zone offset: start a day early, then skip
		// removed or changed occurrences (bounded, in case a rule's remaining dates are all removed).
		const exdates = new Set(e.exdates);
		let cursor = new Date(from.getTime() - DAY);
		for (let i = 0; i < 500; i++) {
			const d = rule.after(cursor, i === 0);
			if (!d) break;
			cursor = d;
			const wall = formatWall(fromFloating(d), e.allDay);
			if (exdates.has(wall) || changed.has(`${e.id}|${wall}`)) continue;
			const start = occurrence(e, wall, 0, e.id, wall).start;
			if (start >= from) {
				consider(start);
				break;
			}
		}
	});
	return next;
}
