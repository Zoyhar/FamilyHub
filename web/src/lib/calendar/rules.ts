import { addMinutes, isWall, parseWall, toFloating, weekday } from './time';
import { RRule } from 'rrule';

export type Freq = 'none' | 'daily' | 'weekly' | 'monthly' | 'yearly';

/** The repeat options the event form offers. A rule it can't show stays as `custom`. */
export interface Repeat {
	freq: Freq;
	interval: number;
	weekdays: number[]; // 0 = Monday
	monthly: 'day' | 'weekday';
	ends: 'never' | 'until' | 'count';
	until: string; // date
	count: number;
	custom: string | null;
}

const DAYS = ['MO', 'TU', 'WE', 'TH', 'FR', 'SA', 'SU'];
const FREQS: Record<Exclude<Freq, 'none'>, string> = { daily: 'DAILY', weekly: 'WEEKLY', monthly: 'MONTHLY', yearly: 'YEARLY' };

function parts(rule: string): Map<string, string> {
	return new Map(
		rule
			.split(';')
			.filter(Boolean)
			.map((p) => {
				const [k, v = ''] = p.split('=');
				return [k.toUpperCase(), v] as [string, string];
			})
	);
}

function join(p: Map<string, string>): string {
	return [...p].map(([k, v]) => `${k}=${v}`).join(';');
}

/** "2027-03-16" → "20270316T235959Z": an inclusive last day as a floating UNTIL. */
function untilOf(date: string): string {
	return `${date.replaceAll('-', '')}T235959Z`;
}

function untilToDate(v: string): string {
	return `${v.slice(0, 4)}-${v.slice(4, 6)}-${v.slice(6, 8)}`;
}

/** The nth weekday of the month a date falls on: 1..4, or -1 for the last one. */
export function nthWeekday(date: string): number {
	const day = parseWall(date).d;
	const n = Math.ceil(day / 7);
	return n >= 5 ? -1 : n;
}

export function defaultRepeat(start: string): Repeat {
	return { freq: 'none', interval: 1, weekdays: [weekday(start)], monthly: 'day', ends: 'never', until: start.slice(0, 10), count: 10, custom: null };
}

export function toRule(r: Repeat, start: string): string | null {
	if (r.custom) return r.custom;
	if (r.freq === 'none') return null;
	const p = new Map<string, string>([['FREQ', FREQS[r.freq]]]);
	if (r.interval > 1) p.set('INTERVAL', String(Math.floor(r.interval)));
	if (r.freq === 'weekly') {
		const days = [...new Set(r.weekdays)].sort();
		p.set('BYDAY', (days.length ? days : [weekday(start)]).map((d) => DAYS[d]).join(','));
	}
	if (r.freq === 'monthly' && r.monthly === 'weekday') p.set('BYDAY', `${nthWeekday(start)}${DAYS[weekday(start)]}`);
	if (r.ends === 'until' && r.until) p.set('UNTIL', untilOf(r.until));
	if (r.ends === 'count') p.set('COUNT', String(Math.max(1, Math.floor(r.count) || 1)));
	return join(p);
}

export function fromRule(rule: string | null, start: string): Repeat {
	const r = defaultRepeat(start);
	if (!rule) return r;
	const p = parts(rule);
	const freq = Object.entries(FREQS).find(([, v]) => v === p.get('FREQ'))?.[0] as Repeat['freq'] | undefined;
	const known = new Set(['FREQ', 'INTERVAL', 'BYDAY', 'UNTIL', 'COUNT', 'WKST']);
	const until = p.has('UNTIL') ? untilToDate(p.get('UNTIL')!) : null;
	if (!freq || [...p.keys()].some((k) => !known.has(k)) || (until !== null && !isWall(until))) return { ...r, custom: rule };
	r.freq = freq;
	r.interval = Number(p.get('INTERVAL') ?? 1) || 1;
	const byday = p.get('BYDAY');
	if (byday) {
		if (freq === 'weekly') {
			const days = byday.split(',').map((d) => DAYS.indexOf(d));
			if (days.some((d) => d < 0)) return { ...r, custom: rule };
			r.weekdays = days;
		} else if (freq === 'monthly' && byday === `${nthWeekday(start)}${DAYS[weekday(start)]}`) {
			r.monthly = 'weekday';
		} else {
			return { ...r, custom: rule };
		}
	}
	if (until) {
		r.ends = 'until';
		r.until = until;
	} else if (p.has('COUNT')) {
		r.ends = 'count';
		r.count = Number(p.get('COUNT')) || 1;
	}
	return r;
}

/**
 * Splits a series at one of its occurrences for "this and following": `before` ends just before it,
 * `after` is the rule of the new series starting there, with any COUNT reduced accordingly.
 */
export function splitRule(rule: string, seriesStart: string, at: string): { before: string; after: string } {
	const p = parts(rule);
	const after = new Map(p);
	if (p.has('COUNT')) {
		const r = new RRule({ ...RRule.parseString(rule), dtstart: toFloating(parseWall(seriesStart)) });
		const done = r.between(toFloating(parseWall(seriesStart)), new Date(toFloating(parseWall(at)).getTime() - 60_000), true).length;
		after.set('COUNT', String(Math.max(1, Number(p.get('COUNT')) - done)));
	}
	const before = new Map(p);
	before.delete('COUNT');
	const last = at.length === 10 ? `${at}T00:00` : at;
	before.set('UNTIL', `${addMinutes(last, -1).replaceAll('-', '').replace(':', '')}00Z`);
	return { before: join(before), after: join(after) };
}
