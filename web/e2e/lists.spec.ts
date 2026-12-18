import { expect, test, type Browser, type Page } from '@playwright/test';

const alice = process.env.E2E_USER_A ?? 'alice@example.com';
const bob = process.env.E2E_USER_B ?? 'bob@example.com';

async function as(browser: Browser, email: string): Promise<Page> {
	const context = await browser.newContext({ extraHTTPHeaders: { 'X-Dev-User': email } });
	return context.newPage();
}

// Alice is the instance's first user; she creates a household and invites Bob, who joins on sign-in.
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

async function createList(page: Page, title: string, kind?: string) {
	await page.goto('/lists/new');
	if (kind) await page.getByText(kind, { exact: true }).click();
	await page.getByLabel('Name').fill(title);
	await page.getByRole('button', { name: 'Create list' }).click();
	await expect(page.getByRole('heading', { name: title })).toBeVisible();
}

async function addItem(page: Page, text: string, placeholder = 'Add an item') {
	await page.getByPlaceholder(placeholder).fill(text);
	await page.getByRole('button', { name: 'Add', exact: true }).click();
	await expect(page.getByRole('button', { name: text, exact: true })).toBeVisible();
}

// Other people see changes at their next sync; reloading starts one instead of waiting for the poll.
async function openList(page: Page, title: string) {
	const link = page.getByRole('link', { name: new RegExp(title) });
	await page.goto('/lists');
	await expect(async () => {
		if (!(await link.isVisible())) await page.reload();
		await expect(link).toBeVisible({ timeout: 2_000 });
	}).toPass();
	await link.click();
}

function items(page: Page) {
	return page
		.locator('.item')
		.evaluateAll((els) =>
			els.map((e) => `${e.classList.contains('checked') ? '[x]' : '[ ]'} ${e.querySelector('.text span')?.textContent}`)
		);
}

test('offline edits from two people converge', async ({ browser }) => {
	const title = `Groceries ${Date.now()}`;
	const a = await as(browser, alice);
	const b = await as(browser, bob);

	await createList(a, title);
	await addItem(a, 'Milk');
	await addItem(a, 'Bread');

	await openList(b, title);
	await expect(b.getByRole('button', { name: 'Bread', exact: true })).toBeVisible();

	await b.context().setOffline(true);
	await expect(b.getByText('Offline: your changes are kept on this device.')).toBeVisible();
	await addItem(b, 'Eggs');
	await b.getByRole('checkbox', { name: 'Milk' }).check();

	await addItem(a, 'Butter');
	await a.getByRole('button', { name: 'Bread', exact: true }).click();
	await a.getByLabel('Edit').fill('Brown bread');
	const pushed = a.waitForResponse((r) => r.url().endsWith('/api/v1/sync') && !!r.request().postData()?.includes('Brown bread'));
	await a.getByRole('button', { name: 'Save' }).click();
	await pushed;

	await b.context().setOffline(false);
	await expect(b.getByRole('button', { name: 'Brown bread', exact: true })).toBeVisible();
	await a.evaluate(() => window.dispatchEvent(new Event('online')));
	await expect(a.getByRole('button', { name: 'Eggs', exact: true })).toBeVisible();

	await expect.poll(async () => [...(await items(a))].sort()).toEqual(
		['[ ] Brown bread', '[ ] Butter', '[ ] Eggs', '[x] Milk'].sort()
	);
	expect(await items(b)).toEqual(await items(a));
});

test('a wish list hides reservations from its owner', async ({ browser }) => {
	const title = `Wishes ${Date.now()}`;
	const a = await as(browser, alice);
	const b = await as(browser, bob);

	await createList(a, title, 'Gift list');
	await addItem(a, 'Book', 'Add a wish');

	await openList(b, title);
	await b.getByRole('button', { name: 'I’ll give it' }).click();
	await expect(b.getByText('You’re giving it')).toBeVisible();
	await expect(b.getByPlaceholder('Add a wish')).toHaveCount(0);

	await a.reload();
	await expect(a.getByRole('button', { name: 'Book', exact: true })).toBeVisible();
	await expect(a.getByText(/Reserved by|giving it/)).toHaveCount(0);
});
