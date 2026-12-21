import { expect, test, type Page } from '@playwright/test';
import { alice, as, bob, setUpFamily } from './family';

setUpFamily();

/** A date n days from today, in the calendar's zone. */
function inDays(n: number): string {
	const d = new Date(Date.now() + n * 86_400_000);
	return new Intl.DateTimeFormat('en-CA', { timeZone: 'Europe/Brussels' }).format(d);
}

async function createCalendar(page: Page, name: string) {
	await page.goto('/calendar/calendars?new=1');
	await page.getByLabel('Name').fill(name);
	await page.getByRole('button', { name: 'Create' }).click();
	await expect(page.getByRole('button', { name })).toBeVisible();
}

async function createEvent(page: Page, calendar: string, title: string, date: string, repeat?: string) {
	await page.goto(`/calendar/new?date=${date}`);
	await page.getByLabel('Title').fill(title);
	// The picker only shows when there is a choice, e.g. not for someone's very first calendar.
	const picker = page.getByRole('combobox', { name: /^Calendar/ });
	if ((await picker.count()) > 0) await picker.selectOption({ label: calendar });
	if (repeat) await page.getByLabel('Repeat').selectOption(repeat);
	await page.getByRole('button', { name: 'Add event' }).click();
	await expect(page.getByRole('heading', { name: title })).toBeVisible();
}

/** The day's events in month view; reloads until title shows (others see changes at their next sync). */
async function openDay(page: Page, date: string, title: string) {
	const row = page.getByRole('link', { name: new RegExp(title) });
	await page.goto(`/calendar?view=month&day=${date}`);
	await expect(async () => {
		if (!(await row.isVisible())) await page.reload();
		await expect(row).toBeVisible({ timeout: 2_000 });
	}).toPass();
	return row;
}

test('an event edited offline and online keeps both changes', async ({ browser }) => {
	const stamp = Date.now();
	const calendar = `Family ${stamp}`;
	const day = inDays(5);
	const a = await as(browser, alice);
	const b = await as(browser, bob);

	await createCalendar(a, calendar);
	await createEvent(a, calendar, `Swim ${stamp}`, day);

	await (await openDay(b, day, `Swim ${stamp}`)).click();
	await b.context().setOffline(true);
	await b.getByRole('button', { name: 'Edit' }).click();
	await b.getByLabel('Title').fill(`Swim lesson ${stamp}`);
	await b.getByRole('button', { name: 'Save' }).click();
	await expect(b.getByRole('heading', { name: `Swim lesson ${stamp}` })).toBeVisible();

	await a.getByRole('button', { name: 'Edit' }).click();
	await a.getByLabel('Place').fill('Municipal pool');
	const pushed = a.waitForResponse((r) => r.url().endsWith('/api/v1/sync') && !!r.request().postData()?.includes('Municipal pool'));
	await a.getByRole('button', { name: 'Save' }).click();
	await pushed;

	await b.context().setOffline(false);
	await expect(b.getByText('Municipal pool')).toBeVisible();
	await a.reload();
	await expect(a.getByRole('heading', { name: `Swim lesson ${stamp}` })).toBeVisible();
	await expect(a.getByText('Municipal pool')).toBeVisible();
});

test('changing one occurrence of a weekly event leaves the others', async ({ browser }) => {
	const stamp = Date.now();
	const calendar = `Clubs ${stamp}`;
	const title = `Judo ${stamp}`;
	const [first, second, third] = [inDays(3), inDays(10), inDays(17)];
	const a = await as(browser, alice);
	const b = await as(browser, bob);

	await createCalendar(a, calendar);
	await createEvent(a, calendar, title, first, 'weekly');

	await (await openDay(a, second, title)).click();
	await a.getByRole('button', { name: 'Edit' }).click();
	await a.getByRole('button', { name: 'Only this one' }).click();
	const startTime = a.locator('input[type=time]').first();
	await startTime.fill('11:00');
	await startTime.dispatchEvent('change');
	const pushed = a.waitForResponse((r) => r.url().endsWith('/api/v1/sync') && !!r.request().postData()?.includes('recurrenceOf'));
	await a.getByRole('button', { name: 'Save' }).click();
	await pushed;

	for (const [day, time] of [
		[first, /09:00/],
		[second, /11:00/],
		[third, /09:00/]
	] as const) {
		await expect(await openDay(b, day, title)).toContainText(time);
	}
});

test('the month view follows its arrows and the scroll', async ({ browser }) => {
	const a = await as(browser, alice);
	await a.goto('/calendar?view=month');
	const month = (offset: number) => {
		const d = new Date();
		const n = new Date(d.getFullYear(), d.getMonth() + offset, 1);
		return `${n.getFullYear()}-${String(n.getMonth() + 1).padStart(2, '0')}`;
	};
	await expect(a.locator(`[data-month="${month(0)}"]`)).toBeInViewport();
	await a.getByRole('button', { name: 'Next month' }).click();
	await expect(a.locator(`[data-month="${month(1)}"] h3`)).toBeInViewport();
	await expect(a.getByRole('heading', { level: 2 }).first()).toHaveText(await a.locator(`[data-month="${month(1)}"] h3`).innerText());

	const scroller = a.locator('.scroller');
	await scroller.evaluate((el) => el.scrollBy(0, el.scrollHeight));
	await expect(a.locator(`[data-month="${month(14)}"]`)).toBeAttached();
	await a.getByRole('button', { name: 'Today', exact: true }).click();
	await expect(a.locator(`[data-month="${month(0)}"] h3`)).toBeInViewport();
});

test('a comment belongs to the occurrence it was written on', async ({ browser }) => {
	const stamp = Date.now();
	const calendar = `Lessons ${stamp}`;
	const title = `Piano ${stamp}`;
	const [first, second] = [inDays(4), inDays(11)];
	const a = await as(browser, alice);
	const b = await as(browser, bob);

	await createCalendar(a, calendar);
	await createEvent(a, calendar, title, first, 'weekly');

	await (await openDay(b, second, title)).click();
	const text = `Bring the scores ${stamp}`;
	await b.getByRole('textbox', { name: 'Write a comment' }).fill(text);
	const pushed = b.waitForResponse((r) => r.url().endsWith('/api/v1/sync') && !!r.request().postData()?.includes(text));
	await b.getByRole('button', { name: 'Send' }).click();
	await pushed;

	await expect(async () => {
		await (await openDay(a, second, title)).click();
		await expect(a.getByText(text)).toBeVisible({ timeout: 2_000 });
	}).toPass();
	await (await openDay(a, first, title)).click();
	await expect(a.getByRole('heading', { name: title })).toBeVisible();
	await expect(a.getByText(text)).toHaveCount(0);
});
