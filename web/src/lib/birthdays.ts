export interface UpcomingBirthday {
	/** Days from today; 0 means today. */
	inDays: number;
	/** Age reached on that day. */
	turns: number;
	date: Date;
}

function parse(birthdate: string): { year: number; month: number; day: number } | null {
	const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(birthdate);
	if (!match) return null;
	return { year: Number(match[1]), month: Number(match[2]) - 1, day: Number(match[3]) };
}

function startOfDay(d: Date): Date {
	return new Date(d.getFullYear(), d.getMonth(), d.getDate());
}

/** Feb 29 birthdays are celebrated on Feb 28 in non-leap years. */
function birthdayIn(year: number, month: number, day: number): Date {
	const date = new Date(year, month, day);
	return date.getMonth() === month ? date : new Date(year, month + 1, 0);
}

export function nextBirthday(birthdate: string, today: Date = new Date()): UpcomingBirthday | null {
	const b = parse(birthdate);
	if (!b) return null;
	const start = startOfDay(today);
	let date = birthdayIn(start.getFullYear(), b.month, b.day);
	if (date < start) date = birthdayIn(start.getFullYear() + 1, b.month, b.day);
	const inDays = Math.round((date.getTime() - start.getTime()) / 86_400_000);
	return { inDays, turns: date.getFullYear() - b.year, date };
}

export function age(birthdate: string, today: Date = new Date()): number | null {
	const next = nextBirthday(birthdate, today);
	if (!next) return null;
	return next.inDays === 0 ? next.turns : next.turns - 1;
}

export function formatBirthdate(birthdate: string, locale: string): string {
	const b = parse(birthdate);
	if (!b) return birthdate;
	return new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'long', year: 'numeric' }).format(
		new Date(b.year, b.month, b.day)
	);
}

export function formatDayMonth(date: Date, locale: string): string {
	return new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'long' }).format(date);
}
