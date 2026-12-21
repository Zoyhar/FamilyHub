import { expect, test, type Browser, type Page, type Response } from '@playwright/test';

export const alice = process.env.E2E_USER_A ?? 'alice@example.com';
export const bob = process.env.E2E_USER_B ?? 'bob@example.com';

/** A separate browser session signed in as email (dev auth mode). */
export async function as(browser: Browser, email: string): Promise<Page> {
	const context = await browser.newContext({
		extraHTTPHeaders: { 'X-Dev-User': email },
		locale: 'en-US',
		timezoneId: 'Europe/Brussels'
	});
	const page = await context.newPage();
	page.on('pageerror', (e) => problems.push(`${email}: ${page.url()} threw ${e.stack ?? e}`));
	page.on('console', (m) => {
		// Svelte and the app's error hook report crashes here; failed requests are expected offline.
		if (m.type() === 'error' && !m.text().startsWith('Failed to load resource')) problems.push(`${email}: ${page.url()} logged ${m.text()}`);
	});
	page.on('response', (r) => void checkIds(r).catch(() => undefined));
	return page;
}

const problems: string[] = [];

/**
 * Lists on screen are keyed by id: the same id twice in one answer would crash the page showing it.
 * Address suggestions come from outside and may repeat: their field doesn't rely on ids.
 */
async function checkIds(response: Response): Promise<void> {
	if (!response.url().includes('/api/v1/') || response.url().includes('/places/') || !response.headers()['content-type']?.includes('json')) return;
	const walk = (value: unknown, path: string) => {
		if (Array.isArray(value)) {
			const keys = value.map((v) => (v && typeof v === 'object' ? ((v as { id?: string }).id ?? v) : v));
			if (new Set(keys).size < keys.length) problems.push(`duplicates in ${path} of ${response.url()}`);
			value.forEach((v, i) => walk(v, `${path}[${i}]`));
		} else if (value && typeof value === 'object') {
			for (const [k, v] of Object.entries(value)) walk(v, `${path}.${k}`);
		}
	};
	walk(await response.json(), '');
}

/** For the test that provokes a crash: checks that one was reported, and forgives it. */
export function expectCrash(): void {
	expect(problems.splice(0)).not.toEqual([]);
}

/** Runs in every spec that sets up the family: a page that crashed fails its test, whatever the test checks. */
function failOnCrashes(): void {
	test.beforeEach(() => void problems.splice(0));
	test.afterEach(() => expect(problems, 'pages crashed or logged errors').toEqual([]));
}

/** Cuts the network once the app is stored for offline use, as it is a few seconds after the first visit. */
export async function goOffline(page: Page): Promise<void> {
	await page.waitForFunction(() => navigator.serviceWorker.controller?.state === 'activated');
	await page.context().setOffline(true);
}

/** Alice is the instance's first user; she creates a household and invites Bob, who joins on sign-in. */
export function setUpFamily(): void {
	failOnCrashes();
	test.beforeAll(async ({ playwright, baseURL }) => {
		const api = async (email: string) =>
			playwright.request.newContext({ baseURL: `${baseURL}/api/v1/`, extraHTTPHeaders: { 'X-Dev-User': email } });
		const a = await api(alice);
		expect((await a.get('me')).ok()).toBe(true);
		const households = await (await a.get('households')).json();
		if (households.length === 0) {
			const created = await a.post('households', { data: { name: 'E2E family' } });
			const { id } = await created.json();
			expect((await a.post(`households/${id}/invitations`, { data: { email: bob, role: 'member' } })).ok()).toBe(true);
		}
		const b = await api(bob);
		expect((await b.get('me')).ok()).toBe(true);
	});
}
