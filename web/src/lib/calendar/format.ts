import { i18n, t, tp } from '../i18n/index.svelte';
import type { Occurrence } from './occurrences';
import { fromRule, nthWeekday } from './rules';
import { addDays, parseWall, today, weekday } from './time';

export const PALETTE = ['#e4572e', '#f3a712', '#29a36a', '#14a3a3', '#3b82f6', '#8e5cd9', '#e0559b', '#6b7280'];

/** Weekday name, 0 = Monday. */
export function weekdayName(i: number, style: 'long' | 'short' | 'narrow' = 'long'): string {
	return new Intl.DateTimeFormat(i18n.locale, { weekday: style, timeZone: 'UTC' }).format(new Date(Date.UTC(2024, 0, 1 + i)));
}

function dateOf(date: string): Date {
	const w = parseWall(date);
	return new Date(w.y, w.m - 1, w.d);
}

export function formatDate(date: string, opts: Intl.DateTimeFormatOptions = { day: 'numeric', month: 'long', year: 'numeric' }): string {
	return new Intl.DateTimeFormat(i18n.locale, opts).format(dateOf(date));
}

export function monthTitle(year: number, month: number): string {
	return new Intl.DateTimeFormat(i18n.locale, { month: 'long', year: 'numeric' }).format(new Date(year, month - 1, 1));
}

export function dayHeading(date: string): string {
	const now = today();
	const label = formatDate(date, { weekday: 'long', day: 'numeric', month: 'long' });
	if (date === now) return `${t('calendar.today')} · ${label}`;
	if (date === addDays(now, 1)) return `${t('calendar.tomorrow')} · ${label}`;
	return label;
}

const timeOf = (d: Date) => new Intl.DateTimeFormat(i18n.locale, { hour: '2-digit', minute: '2-digit' }).format(d);

/** "18:30 – 19:30", "All day", or the dates when it spans several days. */
export function timeRange(o: Occurrence): string {
	if (o.allDay) {
		if (o.startWall === o.endWall) return t('calendar.allDay');
		return `${formatDate(o.startWall, { day: 'numeric', month: 'short' })} – ${formatDate(o.endWall, { day: 'numeric', month: 'short' })}`;
	}
	const sameDay = o.start.toDateString() === o.end.toDateString();
	if (sameDay) return `${timeOf(o.start)} – ${timeOf(o.end)}`;
	const day = (d: Date) => new Intl.DateTimeFormat(i18n.locale, { day: 'numeric', month: 'short' }).format(d);
	return `${day(o.start)} ${timeOf(o.start)} – ${day(o.end)} ${timeOf(o.end)}`;
}

/** A repeat rule in words, for the subset the form offers; anything else is just "Repeats". */
export function describeRule(rule: string | null, start: string): string {
	if (!rule) return '';
	const r = fromRule(rule, start);
	if (r.custom || r.freq === 'none') return t('calendar.describe.custom');
	const day = parseWall(start).d;
	let text: string;
	switch (r.freq) {
		case 'daily':
			text = tp('calendar.describe.daily', r.interval);
			break;
		case 'weekly': {
			const days = new Intl.ListFormat(i18n.locale, { type: 'conjunction' }).format(r.weekdays.map((d) => weekdayName(d)));
			text = tp('calendar.describe.weekly', r.interval, { days });
			break;
		}
		case 'monthly':
			text =
				r.monthly === 'weekday'
					? tp('calendar.describe.monthlyWeekday', r.interval, {
							nth: t(`calendar.nth.${nthWeekday(start)}` as 'calendar.nth.1'),
							weekday: weekdayName(weekday(start))
						})
					: tp('calendar.describe.monthlyDay', r.interval, { day });
			break;
		case 'yearly':
			text = tp('calendar.describe.yearly', r.interval);
			break;
	}
	if (r.ends === 'until') return t('calendar.describe.until', { rule: text, date: formatDate(r.until) });
	if (r.ends === 'count') return tp('calendar.describe.count', r.count, { rule: text });
	return text;
}

/** Google Maps link for a place: Google places open their own page, others their exact coordinates. */
export function mapsUrl(place: { id: string; address: string; lat: number; lng: number }): string {
	const q = new URLSearchParams({ api: '1' });
	if (place.id.startsWith('google:')) {
		q.set('query', place.address);
		q.set('query_place_id', place.id.slice('google:'.length));
	} else {
		q.set('query', `${place.lat},${place.lng}`);
	}
	return `https://www.google.com/maps/search/?${q}`;
}
