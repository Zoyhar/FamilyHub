import { describe, expect, it } from 'vitest';
import { en } from './en';
import { fr } from './fr';
import { format, negotiate } from './index.svelte';

const placeholders = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();

describe('catalogs', () => {
	it('have the same keys', () => {
		expect(Object.keys(fr).sort()).toEqual(Object.keys(en).sort());
	});

	it('use the same placeholders per key', () => {
		for (const key of Object.keys(en) as (keyof typeof en)[]) {
			expect(placeholders(fr[key]), key).toEqual(placeholders(en[key]));
		}
	});

	it('have no empty messages', () => {
		for (const [key, value] of [...Object.entries(en), ...Object.entries(fr)]) {
			expect(value.trim(), key).not.toBe('');
		}
	});
});

describe('negotiate', () => {
	it('picks the first supported base language', () => {
		expect(negotiate(['de-DE', 'fr-BE', 'en-US'])).toBe('fr');
		expect(negotiate(['en-GB'])).toBe('en');
	});

	it('falls back to English', () => {
		expect(negotiate(['nl-BE'])).toBe('en');
		expect(negotiate([])).toBe('en');
	});
});

describe('format', () => {
	it('replaces known placeholders and keeps unknown ones', () => {
		expect(format('Hi {name} {x}', { name: 'Ana' })).toBe('Hi Ana {x}');
	});
});
