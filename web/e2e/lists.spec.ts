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
	await expect(page.getByRole('heading', { name: title })).toBeVisible();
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

const redPng = Buffer.from(
	'iVBORw0KGgoAAAANSUhEUgAAAEAAAAAwCAIAAAAuKetIAAAAV0lEQVR4Xu3RAQkAIQAEQTXNh7A/xpJPsQgzCe7YefY3XrZeHv9zoKZATYGaAjUFagrUFKgpUFOgpkBNgZoCNQVqCtQUqClQU6CmQE2BmgI1BWoK1BSoXVaXAYyX6qBHAAAAAElFTkSuQmCC',
	'base64'
);

async function openItem(page: Page, text: string) {
	await page.getByRole('link', { name: `Photos and comments for “${text}”` }).click();
	await expect(page.getByRole('heading', { name: text })).toBeVisible();
}

test('a photo and a comment added offline reach the others', async ({ browser }) => {
	const title = `Photos ${Date.now()}`;
	const a = await as(browser, alice);
	const b = await as(browser, bob);

	await createList(a, title);
	await addItem(a, 'Milk');
	await openItem(a, 'Milk');

	await a.context().setOffline(true);
	await a.locator('input[type=file]').setInputFiles({ name: 'milk.png', mimeType: 'image/png', buffer: redPng });
	await expect(a.locator('.unsent')).toHaveCount(1);
	await a.getByLabel('Write a comment').fill('The green bottle');
	await a.getByRole('button', { name: 'Send' }).click();
	await expect(a.getByText('The green bottle')).toBeVisible();

	const uploaded = a.waitForResponse((r) => r.url().includes('/api/v1/photos/') && r.request().method() === 'PUT');
	await a.context().setOffline(false);
	expect((await uploaded).status()).toBe(200);
	await expect(a.locator('.unsent')).toHaveCount(0);

	await openList(b, title);
	const details = b.getByRole('link', { name: 'Photos and comments for “Milk”' });
	await expect(async () => {
		await b.reload();
		await expect(details).toContainText('1', { timeout: 2_000 });
	}).toPass();
	await details.click();
	await expect(b.getByText('The green bottle')).toBeVisible();
	const thumb = b.locator('button.thumb img');
	await expect(thumb).toHaveCount(1);
	await expect.poll(() => thumb.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBeGreaterThan(0);
});

test('givers’ comments on a wish stay hidden from the recipient', async ({ browser }) => {
	const title = `Secret ${Date.now()}`;
	const a = await as(browser, alice);
	const b = await as(browser, bob);

	await createList(a, title, 'Gift list');
	await addItem(a, 'Scarf', 'Add a wish');

	await openList(b, title);
	await openItem(b, 'Scarf');
	const pushed = b.waitForResponse((r) => r.url().endsWith('/api/v1/sync') && !!r.request().postData()?.includes('Buying it'));
	await b.getByLabel('Write a comment').fill('Buying it with Carol');
	await b.getByRole('button', { name: 'Send' }).click();
	await pushed;

	await a.reload();
	await openItem(a, 'Scarf');
	await expect(a.getByText('No comments yet.')).toBeVisible();
	await expect(a.getByText('Buying it with Carol')).toHaveCount(0);
});
