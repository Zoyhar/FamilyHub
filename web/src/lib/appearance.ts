import type { components } from './api/schema';

export type Theme = components['schemas']['Theme'];
export type Accent = components['schemas']['Accent'];

export const THEMES: Theme[] = ['system', 'light', 'dark'];
export const ACCENTS: Accent[] = ['terracotta', 'blue', 'teal', 'green', 'purple', 'pink', 'amber', 'slate'];

/** Swatch colours for the picker; the full palette lives in app.css. */
export const SWATCHES: Record<Accent, string> = {
	terracotta: '#a84733',
	blue: '#2d64c0',
	teal: '#0d706b',
	green: '#29753f',
	purple: '#7449c4',
	pink: '#b03870',
	amber: '#955a00',
	slate: '#4a5568'
};

const KEY = 'familyhub.appearance';
const BACKGROUND = { light: '#f7f3ee', dark: '#1c1a18' };

/**
 * Applies a theme and colour to the page and remembers them for the next start
 * (static/appearance.js reads them before the app loads).
 */
export function applyAppearance(theme: Theme, accent: Accent): void {
	const root = document.documentElement;
	if (theme === 'system') delete root.dataset.theme;
	else root.dataset.theme = theme;
	root.dataset.accent = accent;

	// The browser bar follows the chosen theme, or the device's when the choice is "system".
	const metas = document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]');
	metas.forEach((m) => {
		const media = m.dataset.media ?? m.media;
		m.dataset.media = media;
		const own = media.includes('dark') ? 'dark' : 'light';
		m.content = BACKGROUND[theme === 'system' ? own : theme];
	});

	try {
		localStorage.setItem(KEY, JSON.stringify({ theme, accent }));
	} catch {
		// No storage: the choice still applies now and comes back from the profile next time.
	}
}
