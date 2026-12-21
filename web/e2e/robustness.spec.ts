import { readdirSync } from 'node:fs';
import { join } from 'node:path';
import { expect, test, type Page } from '@playwright/test';
import { alice, as, bob, expectCrash, setUpFamily } from './family';

setUpFamily();

// `as()` fails any test in which a page throws or shows the error page: these tests lead the app into
// the situations where that is most likely.

const uuid = () => crypto.randomUUID();

/** Sends changes straight to the server, as another device would. */
async function push(page: Page, ...mutations: Record<string, unknown>[]) {
	const res = await page.request.post('/api/v1/sync', {
		data: { known: [], calendars: [], mutations: mutations.map((m) => ({ id: uuid(), ...m })) }
	});
	expect(res.ok()).toBe(true);
	const { results } = (await res.json()) as { results: { status: string; code?: string }[] };
	expect(results.filter((r) => r.status !== 'applied')).toEqual([]);
}

/** One of everything, so that every screen has something to show. */
async function seed(page: Page) {
	const households = (await (await page.request.get('/api/v1/households')).json()) as { id: string }[];
	const people = (await (await page.request.get('/api/v1/people')).json()) as { id: string }[];
	const audience = [{ type: 'household', id: households[0].id }];
	const ids = { household: households[0].id, person: people[0].id, list: uuid(), item: uuid(), calendar: uuid(), event: uuid(), group: '' };
	const group = await page.request.post('/api/v1/groups', { data: { name: `Cousins ${Date.now()}`, memberIds: [people[0].id] } });
	ids.group = ((await group.json()) as { id: string }).id;
	await push(
		page,
		{ type: 'createList', targetId: ids.list, kind: 'todo', title: 'Chores', audience },
		{ type: 'createItem', targetId: ids.item, listId: ids.list, text: 'Bins', position: 'V', dueDate: '2027-01-04', assigneeId: people[0].id },
		{ type: 'createCalendar', targetId: ids.calendar, title: 'Clubs', color: '#29a36a', audience },
		{
			type: 'createEvent', targetId: ids.event, calendarId: ids.calendar, title: 'Judo', start: '2027-03-16T18:30', end: '2027-03-16T19:30',
			allDay: false, timeZone: 'Europe/Brussels', rrule: 'FREQ=MONTHLY', participants: [people[0].id], location: 'Hall', notes: 'Kimono'
		}
	);
	return ids;
}

/** Every page of the app, from the files, so that a new page can't be forgotten here. */
function routes(dir = join(import.meta.dirname, '../src/routes'), path = ''): string[] {
	return readdirSync(dir, { withFileTypes: true }).flatMap((f) =>
		f.isDirectory() ? routes(join(dir, f.name), `${path}/${f.name}`) : f.name === '+page.svelte' ? [path || '/'] : []
	);
}

test('every page opens, in both languages and offline', async ({ browser }) => {
	const a = await as(browser, alice);
	await a.goto('/');
	const ids = await seed(a);
	const params: Record<string, string> = {
		'/calendar/event/[id]': ids.event,
		'/lists/[id]': ids.list,
		'/members/groups/[id]': ids.group,
		'/members/households/[id]': ids.household,
		'/members/people/[id]': ids.person
	};
	const pages = routes().map((r) => {
		const base = Object.keys(params).find((p) => r.startsWith(p));
		const url = base ? r.replace('[id]', params[base]).replace('[itemId]', ids.item) : r;
		expect(url, `give ${r} an id in this test`).not.toContain('[');
		return url;
	});
	pages.push('/calendar?view=month&day=2027-03-16', `/calendar/event/${ids.event}/edit?scope=this&at=2027-04-16T18:30`);

	for (const locale of ['en', 'fr']) {
		await a.evaluate((l) => localStorage.setItem('familyhub.locale', l), locale);
		for (const url of pages) {
			await a.goto(url);
			await expect(a.locator('main h1').first(), url).toBeVisible();
		}
	}
	// Client-side navigation while the server can't be reached.
	await a.goto('/');
	await a.waitForLoadState('networkidle');
	await a.route('**/api/v1/**', (r) => r.fulfill({ status: 502, contentType: 'text/html', body: '<h1>Bad gateway</h1>' }));
	for (const name of [/Calendar|Agenda/, /Lists|Listes/, /Members|Membres/]) {
		await a.getByRole('navigation').getByRole('link', { name }).click();
		await expect(a.locator('main h1').first()).toBeVisible();
	}
	await expect(a.getByRole('link', { name: /E2E family|Thelen/ }).first()).toBeVisible();
});

test('addresses with odd parameters still open', async ({ browser }) => {
	const a = await as(browser, alice);
	await a.goto('/');
	const { event } = await seed(a);
	for (const url of [
		'/calendar?view=month&day=tomorrow',
		'/calendar/new?date=2027-99',
		`/calendar/event/${event}?at=never`,
		`/calendar/event/${event}/edit?scope=this`,
		`/calendar/event/${event}/edit?scope=following&at=never`
	]) {
		await a.goto(url);
		await expect(a.locator('main h1').first(), url).toBeVisible();
	}
});

test('clearing dates keeps the event form open', async ({ browser }) => {
	const a = await as(browser, alice);
	await a.goto('/');
	const { event } = await seed(a);
	await a.goto(`/calendar/event/${event}/edit?scope=all`);
	const dates = a.locator('input[type=date]');
	await dates.first().fill('');
	await expect(a.getByLabel('Title')).toHaveValue('Judo');
	await dates.first().fill('2027-03-17');
	await a.getByLabel('Stops').selectOption('until');
	await dates.last().fill('');
	await a.getByRole('button', { name: 'Save' }).click();
	// The browser asks for the missing date instead of sending a rule the server refuses.
	await expect(a.getByLabel('Title')).toHaveValue('Judo');
	await dates.last().fill('2027-12-31');
	await a.getByRole('button', { name: 'Save' }).click();
	await expect(a.getByRole('heading', { name: 'Judo' })).toBeVisible();
});

test('an event whose first day is not one of its days opens after creation', async ({ browser }) => {
	const a = await as(browser, alice);
	await a.goto('/');
	await seed(a);
	await a.goto('/calendar/new?date=2027-03-16'); // a Tuesday
	await a.getByLabel('Title').fill('Choir');
	await a.getByLabel('Repeat').selectOption('weekly');
	await a.getByRole('button', { name: 'Tuesday' }).click();
	await a.getByRole('button', { name: 'Monday' }).click();
	await a.getByRole('button', { name: 'Add event' }).click();
	await expect(a.getByRole('heading', { name: 'Choir' })).toBeVisible();
	await expect(a.getByText('Monday, March 22')).toBeVisible();
});

test('address suggestions of any shape never break the form', async ({ browser }) => {
	const a = await as(browser, alice);
	await a.goto('/');
	await seed(a);
	const place = { id: 'osm:N1', address: 'Wavre, 1300', lat: 50.7, lng: 4.6 };
	const same = { id: 'osm:N1', label: 'Wavre', secondary: '1300 Wavre', place };
	let answer: () => { status: number; json?: unknown; body?: string } = () => ({ status: 200, json: { provider: 'osm', suggestions: [same, same] } });
	await a.route('**/places/suggestions*', (r) => r.fulfill(answer()));
	await a.goto('/calendar/new?date=2027-03-16');
	await a.getByLabel('Title').fill('Market');
	const field = a.getByRole('combobox', { name: 'Place' });
	const suggestions = a.getByRole('listbox', { name: 'Suggested addresses' }).getByRole('option');
	await field.pressSequentially('wavre');
	await expect(suggestions).toHaveCount(2);

	answer = () => ({ status: 200, json: { provider: 'osm', suggestions: [] } });
	await field.pressSequentially(' x');
	await expect(suggestions).toHaveCount(0);
	answer = () => ({ status: 200, body: '<html>captive portal</html>' });
	await field.pressSequentially('y');
	await expect(a.getByText('Address search is unavailable', { exact: false })).toBeVisible();
	await expect(a.getByLabel('Title')).toHaveValue('Market');
});

/** Replaces the app's local database by one an older version, or a fault, left behind. */
async function plantDatabase(page: Page, version: number, rows: Record<string, unknown[]>) {
	await page.goto('/manifest.webmanifest'); // same origin, without the app running
	await page.evaluate(
		async ([version, rows]) => {
			await new Promise((done) => (indexedDB.deleteDatabase('familyhub').onsuccess = done));
			const stores: [string, IDBObjectStoreParameters, number][] = [
				['lists', { keyPath: 'id' }, 1],
				['outbox', { keyPath: 'seq', autoIncrement: true }, 1],
				['uploads', { keyPath: 'id' }, 2],
				['thumbs', { keyPath: 'id' }, 2],
				['calendars', { keyPath: 'id' }, 3],
				['events', { keyPath: 'id' }, 3]
			];
			await new Promise<void>((done, fail) => {
				const open = indexedDB.open('familyhub', version * 10); // Dexie multiplies versions by ten
				open.onupgradeneeded = () => {
					for (const [name, options, since] of stores) {
						if (since > version) continue;
						const store = open.result.createObjectStore(name, options);
						if (name === 'events') store.createIndex('calendarId', 'calendarId');
					}
				};
				open.onerror = () => fail(open.error);
				open.onsuccess = () => {
					const tx = open.result.transaction([...open.result.objectStoreNames], 'readwrite');
					for (const [name, values] of Object.entries(rows)) for (const v of values) tx.objectStore(name).put(v);
					tx.oncomplete = () => (open.result.close(), done());
					tx.onerror = () => fail(tx.error);
				};
			});
		},
		[version, rows] as const
	);
}

const oldList = { id: 'l-old', kind: 'todo', title: 'Old list', version: 1 };
const oldEvent = { id: 'e-old', calendarId: 'c-old', title: 'Old event', start: '2027-01-04T10:00', end: '2027-01-04T11:00' };
const current = 5;

for (const [name, version, rows] of [
	['the first version', 1, { lists: [oldList] }],
	['before calendars', 2, { lists: [oldList] }],
	['before comments on events', 3, { calendars: [{ id: 'c-old', name: 'Old', version: 1 }], events: [oldEvent] }],
	['before alarms', 4, { calendars: [{ id: 'c-old', name: 'Old', version: 1 }], events: [{ ...oldEvent, comments: [], photos: [] }] }],
	['the current version, damaged', current, { lists: [oldList], calendars: [{ id: 'c-old' }], events: [oldEvent] }]
] as const) {
	test(`local data from ${name} doesn't blank the app and keeps unsent changes`, async ({ browser }) => {
		const a = await as(browser, alice);
		await a.goto('/');
		const { list } = await seed(a);
		const text = `Unsent ${Date.now()}`;
		const mutation = { id: uuid(), type: 'createItem', targetId: uuid(), listId: list, text, position: 'W' };
		await plantDatabase(a, version, { ...rows, outbox: [{ mutation }] });

		await a.goto(`/lists/${list}`);
		await expect(a.getByRole('heading', { name: 'Chores' })).toBeVisible();
		await expect(a.getByRole('button', { name: text, exact: true })).toBeVisible();
		await a.goto('/lists');
		await expect(a.getByText('Old list')).toHaveCount(0);

		const b = await as(browser, bob);
		await b.goto(`/lists/${list}`);
		await expect(b.getByRole('button', { name: text, exact: true })).toBeVisible();
	});
}

test('a change the server refuses to read doesn’t block the others', async ({ browser }) => {
	const a = await as(browser, alice);
	await a.goto('/');
	const { list } = await seed(a);
	const item = (text: string, extra = {}) => ({ mutation: { id: uuid(), type: 'createItem', targetId: uuid(), listId: list, text, position: 'W', ...extra } });
	const [first, last] = [`First ${Date.now()}`, `Last ${Date.now()}`];
	await plantDatabase(a, current, { outbox: [item(first), item('Broken', { checked: 'yes' }), item(last)] });
	await a.goto(`/lists/${list}`);
	await expect(a.getByText('Some changes were refused', { exact: false })).toBeVisible();

	const b = await as(browser, bob);
	await b.goto(`/lists/${list}`);
	await expect(b.getByRole('button', { name: first, exact: true })).toBeVisible();
	await expect(b.getByRole('button', { name: last, exact: true })).toBeVisible();
	await expect(b.getByRole('button', { name: 'Broken' })).toHaveCount(0);
});

test('a page that crashes says so, and the rest of the app still works', async ({ browser }) => {
	const a = await as(browser, alice);
	await a.goto('/');
	const { person } = await seed(a);
	await a.route(`**/api/v1/people/${person}`, (r) => r.fulfill({ json: { id: person, displayName: 'Nobody', kind: 'full' } }));
	await a.goto(`/members/people/${person}`);
	await expect(a.getByRole('heading', { name: 'This page stopped working' })).toBeVisible();
	await a.getByText('Technical details').click();
	await expect(a.locator('pre')).toContainText('TypeError');
	expectCrash();

	await a.getByRole('link', { name: 'Back to home' }).click();
	await a.getByRole('navigation').getByRole('link', { name: 'Lists' }).click();
	await expect(a.getByRole('link', { name: /Chores/ }).first()).toBeVisible();

	await a.goto('/nowhere');
	await expect(a.getByRole('heading', { name: 'This page doesn’t exist.' })).toBeVisible();
});
