/**
 * Event times are wall-clock strings in the event's time zone: "2027-03-16T18:30", or "2027-03-16"
 * for all-day events. "Floating" values hold those wall-clock fields in a UTC Date, which makes
 * arithmetic and recurrence free of daylight-saving effects; only Instant() applies a zone.
 */

export interface Wall {
	y: number;
	m: number; // 1-12
	d: number;
	h: number;
	min: number;
}

const pad = (n: number, w = 2) => String(n).padStart(w, '0');

export function parseWall(v: string): Wall {
	const m = /^(\d{4})-(\d{2})-(\d{2})(?:T(\d{2}):(\d{2}))?$/.exec(v);
	if (!m) throw new Error(`not a wall-clock value: ${v}`);
	return { y: +m[1], m: +m[2], d: +m[3], h: m[4] ? +m[4] : 0, min: m[5] ? +m[5] : 0 };
}

/** Whether v is a complete date, or date and time: a cleared input or an edited address isn't. */
export function isWall(v: string | null | undefined): v is string {
	const m = /^(\d{4})-(\d{2})-(\d{2})(?:T(\d{2}):(\d{2}))?$/.exec(v ?? '');
	if (!m) return false;
	const [y, month, d, h, min] = m.slice(1).map((x) => Number(x ?? 0));
	// February 30 would quietly become March 2.
	const date = new Date(Date.UTC(2000, month - 1, d));
	date.setUTCFullYear(y, month - 1, d);
	return date.getUTCMonth() === month - 1 && date.getUTCDate() === d && h < 24 && min < 60;
}

export function formatWall(w: Wall, allDay: boolean): string {
	const date = `${pad(w.y, 4)}-${pad(w.m)}-${pad(w.d)}`;
	return allDay ? date : `${date}T${pad(w.h)}:${pad(w.min)}`;
}

export function toFloating(w: Wall): Date {
	return new Date(Date.UTC(w.y, w.m - 1, w.d, w.h, w.min));
}

export function fromFloating(d: Date): Wall {
	return { y: d.getUTCFullYear(), m: d.getUTCMonth() + 1, d: d.getUTCDate(), h: d.getUTCHours(), min: d.getUTCMinutes() };
}

/** Shifts a wall-clock string by whole minutes, keeping its format. */
export function addMinutes(v: string, minutes: number): string {
	const allDay = v.length === 10;
	return formatWall(fromFloating(new Date(toFloating(parseWall(v)).getTime() + minutes * 60_000)), allDay);
}

/** Minutes from a to b, both wall-clock strings. */
export function minutesBetween(a: string, b: string): number {
	return Math.round((toFloating(parseWall(b)).getTime() - toFloating(parseWall(a)).getTime()) / 60_000);
}

const formatters = new Map<string, Intl.DateTimeFormat>();

function partsIn(instant: number, zone: string): Wall & { s: number } {
	let f = formatters.get(zone);
	if (!f) {
		const options: Intl.DateTimeFormatOptions = {
			hourCycle: 'h23',
			year: 'numeric',
			month: 'numeric',
			day: 'numeric',
			hour: 'numeric',
			minute: 'numeric',
			second: 'numeric'
		};
		try {
			f = new Intl.DateTimeFormat('en-US', { ...options, timeZone: zone });
		} catch {
			// An older phone may not know a recently renamed zone: its own is the best guess.
			f = new Intl.DateTimeFormat('en-US', options);
		}
		formatters.set(zone, f);
	}
	const p = Object.fromEntries(f.formatToParts(instant).map((x) => [x.type, x.value]));
	return { y: +p.year, m: +p.month, d: +p.day, h: +p.hour % 24, min: +p.minute, s: +p.second };
}

function offsetAt(instant: number, zone: string): number {
	const p = partsIn(instant, zone);
	return Date.UTC(p.y, p.m - 1, p.d, p.h, p.min, p.s) - Math.floor(instant / 1000) * 1000;
}

/**
 * The instant a wall-clock time of the given zone denotes. The rare times a daylight-saving change
 * skips or repeats resolve to one of the instants around them.
 */
export function instant(w: Wall, zone: string): Date {
	const guess = Date.UTC(w.y, w.m - 1, w.d, w.h, w.min);
	const first = guess - offsetAt(guess, zone);
	const second = guess - offsetAt(first, zone);
	const wanted = formatWall(w, false);
	const exact = [first, second].filter((at) => formatWall(partsIn(at, zone), false) === wanted);
	return new Date(Math.min(...(exact.length > 0 ? exact : [first, second])));
}

/** The wall-clock time an instant shows in the given zone. */
export function wallIn(at: Date, zone: string): Wall {
	return partsIn(at.getTime(), zone);
}

export function deviceZone(): string {
	return Intl.DateTimeFormat().resolvedOptions().timeZone || 'Europe/Brussels';
}

/** Today as a date string in the device's zone. */
export function today(): string {
	return formatWall(wallIn(new Date(), deviceZone()), true);
}

export function addDays(date: string, days: number): string {
	return addMinutes(date.slice(0, 10), days * 24 * 60).slice(0, 10);
}

/** Monday-based weekday, 0 = Monday. */
export function weekday(date: string): number {
	return (toFloating(parseWall(date.slice(0, 10))).getUTCDay() + 6) % 7;
}

/** The date it is on this device at an instant. */
export function localDay(at: Date): string {
	return formatWall({ y: at.getFullYear(), m: at.getMonth() + 1, d: at.getDate(), h: 0, min: 0 }, true);
}
