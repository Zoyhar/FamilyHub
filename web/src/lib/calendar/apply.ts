import type { components } from '../api/schema';
import type { Mutation } from '../lists/apply';
import { defaultAlarms } from './alarms';
import { addMinutes, minutesBetween } from './time';
import type { CalendarEvent } from './occurrences';

export type CalendarSnapshot = components['schemas']['Calendar'];
export type CalendarMeta = Omit<CalendarSnapshot, 'full' | 'events' | 'eventIds'>;

export interface CalendarData {
	calendars: Map<string, CalendarMeta>;
	events: Map<string, CalendarEvent>;
}

export function cloneCalendarData(d: CalendarData): CalendarData {
	return {
		calendars: new Map([...d.calendars].map(([id, c]) => [id, { ...c, audience: [...c.audience] }])),
		events: new Map(
			[...d.events].map(([id, e]) => [
				id,
				{
					...e,
					exdates: [...e.exdates],
					participants: [...e.participants],
					audience: [...e.audience],
					comments: e.comments.map((c) => ({ ...c })),
					photos: e.photos.map((p) => ({ ...p })),
					alarms: [...e.alarms]
				}
			])
		)
	};
}

function findFeedback<K extends 'comments' | 'photos'>(d: CalendarData, key: K, id: string): { event: CalendarEvent; index: number } | null {
	for (const event of d.events.values()) {
		const index = event[key].findIndex((x) => x.id === id);
		if (index >= 0) return { event, index };
	}
	return null;
}

function dropEvent(d: CalendarData, id: string): void {
	d.events.delete(id);
	for (const [oid, e] of d.events) if (e.recurrenceOf === id) d.events.delete(oid);
}

/**
 * Like the server: what belongs to single dates of a series follows it to its new time of day, or from `since`
 * on to the series that continues it.
 */
function moveDates(d: CalendarData, from: CalendarEvent, to: CalendarEvent, since = ''): void {
	const moved = (wall: string) => (to.allDay ? wall.slice(0, 10) : wall.slice(0, 10) + to.start.slice(10));
	to.exdates = from.exdates.filter((x) => x.slice(0, 10) >= since).map(moved);
	for (const o of d.events.values()) {
		if (o.recurrenceOf !== from.id || !o.recurrenceId || o.recurrenceId.slice(0, 10) < since) continue;
		const wall = moved(o.recurrenceId);
		if (o.start === o.recurrenceId && o.allDay === to.allDay) {
			o.end = addMinutes(o.end, minutesBetween(o.start, wall));
			o.start = wall;
		}
		o.recurrenceOf = to.id;
		o.recurrenceId = wall;
	}
	if (from !== to) return;
	for (const x of [...to.comments, ...to.photos]) if (x.recurrenceId) x.recurrenceId = moved(x.recurrenceId);
}

/**
 * Applies one queued calendar change to the local view, optimistically; the server's next answer
 * replaces whatever was guessed here. Returns false for mutations that aren't about calendars.
 */
export function applyCalendarMutation(d: CalendarData, m: Mutation, me: string, now = new Date()): boolean {
	switch (m.type) {
		case 'createCalendar':
			if (d.calendars.has(m.targetId) || !m.title || !m.color) return true;
			d.calendars.set(m.targetId, {
				id: m.targetId,
				name: m.title,
				color: m.color.toLowerCase(),
				ownerId: me,
				audience: m.audience ?? [],
				version: 0,
				canManage: true,
				canAddEvents: true
			});
			return true;
		case 'updateCalendar': {
			const c = d.calendars.get(m.targetId);
			if (!c) return true;
			if (m.title !== undefined) c.name = m.title;
			if (m.color !== undefined) c.color = m.color.toLowerCase();
			if (m.audience !== undefined) c.audience = m.audience;
			return true;
		}
		case 'deleteCalendar':
			d.calendars.delete(m.targetId);
			for (const [id, e] of d.events) if (e.calendarId === m.targetId) d.events.delete(id);
			return true;
		case 'createEvent': {
			if (d.events.has(m.targetId) || !m.title || !m.start || !m.end) return true;
			const series = m.recurrenceOf ? d.events.get(m.recurrenceOf) : undefined;
			if (m.recurrenceOf && !series) return true;
			const calendarId = series?.calendarId ?? m.calendarId;
			if (!calendarId || !d.calendars.has(calendarId)) return true;
			d.events.set(m.targetId, {
				id: m.targetId,
				calendarId,
				title: m.title,
				notes: m.notes ?? '',
				location: m.location ?? '',
				...(m.place ? { place: m.place } : {}),
				start: m.start,
				end: m.end,
				allDay: m.allDay ?? false,
				timeZone: m.timeZone ?? 'Europe/Brussels',
				rrule: series ? null : (m.rrule ?? null),
				exdates: [],
				recurrenceOf: series ? series.id : null,
				recurrenceId: series ? (m.recurrenceId ?? null) : null,
				participants: m.participants ?? [],
				customAudience: series ? false : (m.customAudience ?? false),
				audience: m.customAudience ? (m.audience ?? []) : [],
				createdBy: me,
				updatedAt: now.toISOString(),
				canDelete: true,
				canShare: !series,
				comments: [],
				photos: [],
				alarms: [...((series ?? (m.continuesEvent ? d.events.get(m.continuesEvent) : undefined))?.alarms ?? m.alarms ?? [])]
			});
			const continued = m.continuesEvent ? d.events.get(m.continuesEvent) : undefined;
			if (continued) moveDates(d, continued, d.events.get(m.targetId)!, m.start.slice(0, 10));
			return true;
		}
		case 'updateEvent': {
			const e = d.events.get(m.targetId);
			if (!e) return true;
			if (m.title !== undefined) e.title = m.title;
			if (m.notes !== undefined) e.notes = m.notes;
			if (m.location !== undefined) e.location = m.location;
			if (m.place) e.place = m.place;
			else if (m.clearPlace) delete e.place;
			if (m.start !== undefined) e.start = m.start;
			if (m.end !== undefined) e.end = m.end;
			if (m.allDay !== undefined) {
				// The server resets alarms too: "9:00 on the day" makes no sense for a timed event.
				if (m.allDay !== e.allDay && !e.recurrenceOf && e.alarms.length > 0) e.alarms = defaultAlarms(m.allDay);
				e.allDay = m.allDay;
			}
			if (m.timeZone !== undefined) e.timeZone = m.timeZone;
			if (m.rrule !== undefined && !e.recurrenceOf) e.rrule = m.rrule;
			if (e.rrule && (m.start !== undefined || m.allDay !== undefined)) moveDates(d, e, e);
			if (m.participants !== undefined) e.participants = m.participants;
			if (m.customAudience !== undefined) e.customAudience = m.customAudience;
			if (m.audience !== undefined) e.audience = m.audience;
			if (m.calendarId && d.calendars.has(m.calendarId)) {
				e.calendarId = m.calendarId;
				for (const o of d.events.values()) if (o.recurrenceOf === e.id) o.calendarId = m.calendarId;
			}
			e.updatedAt = now.toISOString();
			return true;
		}
		case 'setAlarms': {
			const e = d.events.get(m.targetId);
			const series = e?.recurrenceOf ?? e?.id;
			for (const x of d.events.values()) if (series && (x.id === series || x.recurrenceOf === series)) x.alarms = [...(m.alarms ?? [])];
			return true;
		}
		case 'deleteEvent':
			dropEvent(d, m.targetId);
			return true;
		case 'excludeOccurrence': {
			const e = d.events.get(m.targetId);
			if (!e || !m.recurrenceId) return true;
			if (!e.exdates.includes(m.recurrenceId)) e.exdates.push(m.recurrenceId);
			e.comments = e.comments.filter((c) => c.recurrenceId !== m.recurrenceId);
			e.photos = e.photos.filter((p) => p.recurrenceId !== m.recurrenceId);
			for (const [id, o] of d.events) if (o.recurrenceOf === e.id && o.recurrenceId === m.recurrenceId) d.events.delete(id);
			return true;
		}
		case 'addComment': {
			const e = m.eventId ? d.events.get(m.eventId) : undefined;
			const text = m.text?.trim();
			if (!e || !text || e.comments.some((c) => c.id === m.targetId)) return !!m.eventId;
			e.comments.push({
				id: m.targetId,
				recurrenceId: m.recurrenceId ?? null,
				authorId: me,
				text,
				createdAt: now.toISOString(),
				editedAt: null
			});
			return true;
		}
		case 'editComment': {
			const found = findFeedback(d, 'comments', m.targetId);
			const text = m.text?.trim();
			if (!found || !text) return false;
			const c = found.event.comments[found.index];
			c.text = text;
			c.editedAt = now.toISOString();
			return true;
		}
		case 'deleteComment':
		case 'deletePhoto': {
			const key = m.type === 'deleteComment' ? 'comments' : 'photos';
			const found = findFeedback(d, key, m.targetId);
			found?.event[key].splice(found.index, 1);
			return !!found;
		}
	}
	return false;
}
