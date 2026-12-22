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

test('long texts never make a page wider than a small phone', async ({ browser }) => {
	const a = await as(browser, alice);
	await a.goto('/');
	const ids = await seed(a);
	const word = 'Donaudampfschifffahrtsgesellschaftskapitänsmützen';
	const link = `https://example.com/${'path-'.repeat(30)}`;
	const wishes = uuid();
	await push(
		a,
		{ type: 'updateList', targetId: ids.list, title: word + word.slice(0, 30) },
		{ type: 'updateItem', targetId: ids.item, text: link },
		{ type: 'createItem', targetId: uuid(), listId: ids.list, text: '🎂'.repeat(200), position: 'W' },
		{ type: 'addComment', targetId: uuid(), itemId: ids.item, text: link },
		{ type: 'updateCalendar', targetId: ids.calendar, title: word },
		{ type: 'updateEvent', targetId: ids.event, title: word.repeat(4).slice(0, 200), notes: link, location: word.repeat(6).slice(0, 300) },
		{ type: 'createList', targetId: wishes, kind: 'gift', title: 'Wishes', audience: [] },
		{ type: 'createItem', targetId: uuid(), listId: wishes, text: link, position: 'V' }
	);
	await a.request.patch('/api/v1/me', { data: { displayName: word } });
	await a.request.patch(`/api/v1/households/${ids.household}`, { data: { name: word } });
	await a.setViewportSize({ width: 320, height: 640 });
	const pages = ['/', '/lists', `/lists/${ids.list}`, `/lists/${ids.list}/items/${ids.item}`, `/lists/${wishes}`, '/lists/new', '/calendar', '/calendar?view=month&day=2027-03-16',
		'/calendar/new', '/calendar/calendars', `/calendar/event/${ids.event}`, `/calendar/event/${ids.event}/edit?scope=all`, '/members', `/members/households/${ids.household}`,
		`/members/groups/${ids.group}`, `/members/people/${ids.person}`, '/members/groups/new', '/settings'];
	const wide: string[] = [];
	for (const locale of ['fr', 'en']) {
		await a.evaluate((l) => localStorage.setItem('familyhub.locale', l), locale);
		for (const url of pages) {
			await a.goto(url);
			await expect(a.locator('main h1').first(), url).toBeVisible();
			await a.waitForTimeout(150);
			const width = await a.evaluate(() => document.documentElement.scrollWidth);
			if (width > 320) {
				const who = await a.evaluate(() => [...document.querySelectorAll('main *')].filter((e) => e.getBoundingClientRect().right > 321).map((e) => `${e.tagName}.${e.className}`).slice(-3));
				wide.push(`${locale} ${url}: ${width} ${who}`);
			}
		}
	}
	await a.request.patch('/api/v1/me', { data: { displayName: 'Alice' } });
	await a.request.patch(`/api/v1/households/${ids.household}`, { data: { name: 'E2E family' } });
	expect(wide).toEqual([]);
});

test('the event form keeps what was chosen, and a double tap adds one event', async ({ browser }) => {
	const a = await as(browser, alice);
	await a.goto('/');
	await seed(a);
	await a.goto('/calendar/new?date=2026-12-22'); // a Tuesday
	const title = `Double ${Date.now()}`;
	await a.getByLabel('Title').fill(title);
	await a.locator('input[type=time]').last().fill('23:30');
	await a.locator('input[type=time]').first().fill('09:30');
	await a.locator('input[type=time]').first().dispatchEvent('change');
	await a.getByLabel('Starts').first().fill('2027-01-08');
	await a.getByLabel('Repeat').selectOption('weekly');
	await expect(a.getByRole('button', { name: 'Friday' })).toHaveAttribute('aria-pressed', 'true');
	await expect(a.getByRole('button', { name: 'Tuesday' })).toHaveAttribute('aria-pressed', 'false');
	const sent: string[] = [];
	a.on('request', (r) => {
		if (r.url().endsWith('/sync')) for (const m of (r.postDataJSON() as { mutations: { type: string; title?: string }[] }).mutations) if (m.title === title) sent.push(m.type);
	});
	await a.locator('form button[type=submit]').evaluate((b: HTMLButtonElement) => (b.click(), b.click()));
	await expect(a.getByRole('heading', { name: title })).toBeVisible();
	await expect(a.getByText('Friday, January 8')).toBeVisible();
	await expect.poll(() => sent).toEqual(['createEvent']);
});

test('changes made by one person never leave under someone else’s name', async ({ browser }) => {
	const a = await as(browser, alice);
	await a.goto('/');
	const ids = await seed(a);
	await a.goto(`/lists/${ids.list}`);
	await expect(a.getByText('Bins')).toBeVisible();
	await a.route('**/api/v1/**', (r) => r.abort());
	await a.getByLabel('Add an item').fill('Alice only');
	await a.getByRole('button', { name: 'Add', exact: true }).click();
	await expect(a.getByText('Alice only')).toBeVisible();

	// Bob signs in on the same tablet.
	await a.unroute('**/api/v1/**');
	await a.context().setExtraHTTPHeaders({ 'X-Dev-User': bob });
	const texts: string[] = [];
	a.on('request', (r) => {
		if (r.url().endsWith('/sync')) texts.push(r.postData() ?? '');
	});
	await a.reload();
	await expect.poll(() => texts.length).toBeGreaterThan(0);
	await a.waitForTimeout(500);
	expect(texts.filter((t) => t.includes('Alice only'))).toEqual([]);
});

test('the app notices by itself that the server is back', async ({ browser }) => {
	const a = await as(browser, alice);
	await a.goto('/');
	await expect(a.getByRole('heading', { level: 1 })).toBeVisible();
	await a.route('**/api/v1/**', (r) => r.fulfill({ status: 502, body: 'bad gateway' }));
	await a.reload();
	const banner = a.getByText('can’t be reached', { exact: false }).first();
	await expect(banner).toBeVisible();
	await a.unroute('**/api/v1/**');
	await a.evaluate(() => document.dispatchEvent(new Event('visibilitychange'))); // the next sync
	await expect(banner).toBeHidden();
});
