import { expect, test, type Browser, type Page } from '@playwright/test';

export const alice = process.env.E2E_USER_A ?? 'alice@example.com';
export const bob = process.env.E2E_USER_B ?? 'bob@example.com';

/** A separate browser session signed in as email (dev auth mode). */
export async function as(browser: Browser, email: string): Promise<Page> {
	const context = await browser.newContext({
		extraHTTPHeaders: { 'X-Dev-User': email },
		locale: 'en-US',
		timezoneId: 'Europe/Brussels'
	});
	return context.newPage();
}

/** Alice is the instance's first user; she creates a household and invites Bob, who joins on sign-in. */
export function setUpFamily(): void {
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
