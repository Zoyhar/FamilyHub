import type { CalendarEvent } from './occurrences';

/** Id of the birthdays calendar, built on the device from the birthdates people share. */
export const BIRTHDAYS = 'birthdays';
export const BIRTHDAY_COLOR = '#d6336c';

export interface Birthday {
	personId: string;
	birthdate: string;
}

const isLeap = (y: number) => (y % 4 === 0 && y % 100 !== 0) || y % 400 === 0;

/**
 * One all-day event per birthday and year in [fromYear, toYear]; February 29 falls on the 28th
 * in other years. Ages differ every year, hence separate events rather than a yearly rule.
 */
export function birthdayEvents(people: Birthday[], fromYear: number, toYear: number, title: (personId: string, age: number) => string): CalendarEvent[] {
	const out: CalendarEvent[] = [];
	for (const p of people) {
		const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(p.birthdate);
		if (!m) continue;
		const born = Number(m[1]);
		for (let y = Math.max(fromYear, born); y <= toYear; y++) {
			const day = m[2] === '02' && m[3] === '29' && !isLeap(y) ? '28' : m[3];
			const date = `${String(y).padStart(4, '0')}-${m[2]}-${day}`;
			out.push({
				id: `${BIRTHDAYS}:${p.personId}:${y}`,
				calendarId: BIRTHDAYS,
				title: title(p.personId, y - born),
				notes: '',
				location: '',
				start: date,
				end: date,
				allDay: true,
				timeZone: 'UTC',
				rrule: null,
				exdates: [],
				recurrenceOf: null,
				recurrenceId: null,
				participants: [p.personId],
				customAudience: false,
				audience: [],
				createdBy: p.personId,
				updatedAt: '',
				canDelete: false,
				canShare: false,
				comments: [],
				photos: [],
				alarms: []
			});
		}
	}
	return out;
}

/** The person whose birthday an event is, or null for ordinary events. */
export function birthdayPerson(e: CalendarEvent): string | null {
	return e.calendarId === BIRTHDAYS ? e.participants[0] : null;
}
