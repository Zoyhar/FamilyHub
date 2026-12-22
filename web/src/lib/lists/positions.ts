// Fractional indexing: string keys that sort between any two others, so an item can move
// without renumbering its neighbours. Digits are in ASCII order, which matches SQLite's
// and JavaScript's default string comparison.
const DIGITS = '0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz';

/** Key strictly between a and b; '' is the start, null the end. Keys never end with '0'. */
function midpoint(a: string, b: string | null): string {
	if (b !== null) {
		let n = 0;
		while ((a[n] ?? '0') === b[n]) n++;
		if (n > 0) return b.slice(0, n) + midpoint(a.slice(n), b.slice(n));
	}
	const digitA = a ? DIGITS.indexOf(a[0]) : 0;
	const digitB = b !== null ? DIGITS.indexOf(b[0]) : DIGITS.length;
	if (digitB - digitA > 1) return DIGITS[Math.round((digitA + digitB) / 2)];
	if (b !== null && b.length > 1) return b.slice(0, 1);
	return DIGITS[digitA] + midpoint(a.slice(1), null);
}

/** The next key after a: counting on, rather than halving what is left, keeps the keys of a long-lived list short. */
function next(a: string): string {
	for (let i = a.length - 1; i >= 0; i--) {
		const digit = DIGITS.indexOf(a[i]);
		if (digit < DIGITS.length - 1) return a.slice(0, i) + DIGITS[digit + 1];
	}
	return a + midpoint('', null);
}

/**
 * A position between two neighbours (null = no neighbour on that side).
 * Equal or inverted neighbours, which concurrent edits can produce, fall back to "just after a".
 */
export function positionBetween(a: string | null, b: string | null): string {
	if (a !== null && (b === null || a >= b)) return next(a);
	return midpoint(a ?? '', b);
}

export function compareItems(x: { position: string; id: string }, y: { position: string; id: string }): number {
	if (x.position !== y.position) return x.position < y.position ? -1 : 1;
	return x.id < y.id ? -1 : x.id > y.id ? 1 : 0;
}
