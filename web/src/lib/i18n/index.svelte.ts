import { en } from './en';
import { fr } from './fr';

export const LOCALES = ['fr', 'en'] as const;
export type Locale = (typeof LOCALES)[number];
export type MessageKey = keyof typeof en;
export type Params = Record<string, string | number>;

const FALLBACK: Locale = 'en';
const STORAGE_KEY = 'familyhub.locale';
const catalogs: Record<Locale, Record<MessageKey, string>> = { en, fr };

export function isLocale(value: unknown): value is Locale {
	return typeof value === 'string' && (LOCALES as readonly string[]).includes(value);
}

export function negotiate(preferred: readonly string[]): Locale {
	for (const tag of preferred) {
		const base = tag.toLowerCase().split('-')[0];
		if (isLocale(base)) return base;
	}
	return FALLBACK;
}

export function format(template: string, params?: Params): string {
	if (!params) return template;
	return template.replace(/\{(\w+)\}/g, (match, name: string) =>
		name in params ? String(params[name]) : match
	);
}

function readStored(): Locale | null {
	try {
		const value = localStorage.getItem(STORAGE_KEY);
		return isLocale(value) ? value : null;
	} catch {
		return null;
	}
}

function deviceLocale(): Locale {
	return typeof navigator === 'undefined' ? FALLBACK : negotiate(navigator.languages ?? []);
}

class I18nState {
	/** Explicit user choice; null follows the device language. */
	preference = $state<Locale | null>(typeof window === 'undefined' ? null : readStored());
	locale = $derived<Locale>(this.preference ?? deviceLocale());
}

export const i18n = new I18nState();

export function t(key: MessageKey, params?: Params): string {
	return format(catalogs[i18n.locale][key] ?? catalogs[FALLBACK][key] ?? key, params);
}

type PluralBase = {
	[K in MessageKey]: K extends `${infer Base}.one` ? Base : never;
}[MessageKey];

/** Plural message: picks `${base}.one` or `${base}.other` for count, which is also passed as {count}. */
export function tp(base: PluralBase, count: number, params?: Params): string {
	const rule = new Intl.PluralRules(i18n.locale).select(count) === 'one' ? 'one' : 'other';
	return t(`${base}.${rule}` as MessageKey, { count, ...params });
}

/** Message for an API error code, falling back to a generic message. */
export function errorMessage(code: string | undefined): string {
	const key = `error.${code}`;
	return key in catalogs[i18n.locale] ? t(key as MessageKey) : t('status.error');
}

export function setLocalePreference(preference: Locale | null): void {
	i18n.preference = preference;
	try {
		if (preference) localStorage.setItem(STORAGE_KEY, preference);
		else localStorage.removeItem(STORAGE_KEY);
	} catch {
		// Storage unavailable (private mode): the choice lasts for this session only.
	}
}

export function catalog(locale: Locale): Record<MessageKey, string> {
	return catalogs[locale];
}
