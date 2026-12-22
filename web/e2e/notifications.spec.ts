import { expect, test, type Page, type Worker } from '@playwright/test';
import { alice, as, bob, setUpFamily } from './family';

setUpFamily();

/** Browsers under test have no push service: this stands in for the browser's side of a subscription. */
async function fakePushService(page: Page) {
	await page.context().grantPermissions(['notifications']);
	await page.addInitScript(() => {
		const keys = {
			p256dh: 'BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4',
			auth: 'BTBZMqHH6r4Tts7J_aSIgg'
		};
		const endpoint = 'https://push.invalid/device';
		const subscription = {
			endpoint,
			toJSON: () => ({ endpoint, keys }),
			unsubscribe: async () => (localStorage.removeItem('test.push'), true)
		} as unknown as PushSubscription;
		const current = () => (localStorage.getItem('test.push') ? subscription : null);
		PushManager.prototype.getSubscription = async () => current();
		PushManager.prototype.subscribe = async (options) => {
			if ((options?.applicationServerKey as Uint8Array).length !== 65) throw new Error('not a P-256 key');
			localStorage.setItem('test.push', '1');
			return subscription;
		};
		let permission: NotificationPermission = localStorage.getItem('test.asked') ? 'granted' : 'default';
		Object.defineProperty(Notification, 'permission', { get: () => permission });
		Notification.requestPermission = async () => {
			localStorage.setItem('test.asked', '1');
			return (permission = 'granted');
		};
	});
}

test('turning notifications on, quiet hours, and off again', async ({ browser }) => {
	const a = await as(browser, alice);
	await fakePushService(a);
	await a.goto('/settings');
	const saved = a.waitForResponse((r) => r.url().endsWith('/push/subscriptions'));
	await a.getByRole('button', { name: 'Turn on notifications' }).click();
	expect((await saved).status()).toBe(204);
	await expect(a.getByText('Notifications are on for this device.')).toBeVisible();

	const chosen = a.waitForResponse((r) => r.request().method() === 'PUT' && r.url().endsWith('/notifications/settings'));
	await a.getByLabel('Also in advance').selectOption('3 days before');
	expect(await (await chosen).json()).toMatchObject({ birthdays: true, birthdayDaysBefore: 3, morningAt: '09:00', changed: true, todos: true });

	await a.getByLabel('From').fill('21:30');
	const stored = a.waitForResponse((r) => r.request().method() === 'PUT' && r.url().endsWith('/notifications/settings'));
	await a.getByLabel('From').dispatchEvent('change');
	expect(((await (await stored).json()) as { quietFrom: string }).quietFrom).toBe('21:30');
	await a.reload();
	await expect(a.getByText('Notifications are on for this device.')).toBeVisible();
	await expect(a.getByLabel('From')).toHaveValue('21:30');
	await expect(a.getByLabel('Also in advance')).toHaveValue('3');
	await a.getByLabel('From').fill('');
	await expect(a.getByRole('heading', { name: 'Notifications' })).toBeVisible();

	await a.getByRole('button', { name: 'Turn off on this device' }).click();
	await expect(a.getByRole('button', { name: 'Turn on notifications' })).toBeVisible();
});

/** A shared event tomorrow; returns its id. */
async function createEvent(page: Page, title: string): Promise<string> {
	const [household] = (await (await page.request.get('/api/v1/households')).json()) as { id: string }[];
	const [calendar, event] = [crypto.randomUUID(), crypto.randomUUID()];
	const day = new Date(Date.now() + 86_400_000).toISOString().slice(0, 10);
	const base = { calendarId: calendar, start: `${day}T10:00`, end: `${day}T11:00`, allDay: false, timeZone: 'Europe/Brussels', alarms: [60] };
	const res = await page.request.post('/api/v1/sync', {
		data: {
			known: [],
			calendars: [],
			mutations: [
				{ id: crypto.randomUUID(), type: 'createCalendar', targetId: calendar, title: 'Clubs', color: '#29a36a', audience: [{ type: 'household', id: household.id }] },
				{ id: crypto.randomUUID(), type: 'createEvent', targetId: event, title, ...base }
			]
		}
	});
	const { results } = (await res.json()) as { results: { status: string }[] };
	expect(results.map((r) => r.status)).toEqual(['applied', 'applied']);
	return event;
}

test('reminders are personal, and work offline', async ({ browser }) => {
	const a = await as(browser, alice);
	const b = await as(browser, bob);
	const event = await createEvent(a, 'Dentist');

	await a.goto(`/calendar/event/${event}`);
	await expect(a.getByText('1 hour before')).toBeVisible();
	await b.goto(`/calendar/event/${event}`);
	await b.getByRole('button', { name: 'Remind me' }).click();
	await b.getByRole('button', { name: '1 day before' }).click();
	const pushed = b.waitForResponse((r) => r.url().endsWith('/sync') && !!r.request().postData()?.includes('1440'));
	await b.getByRole('button', { name: 'Done' }).click();
	await expect(b.getByText('1 hour before · 1 day before')).toBeVisible();
	await pushed;
	await b.reload();
	await expect(b.getByText('1 hour before · 1 day before')).toBeVisible();
	await a.reload();
	await expect(a.getByText('1 hour before', { exact: true })).toBeVisible();
});

async function serviceWorker(page: Page): Promise<Worker> {
	await page.waitForFunction(() => navigator.serviceWorker.controller?.state === 'activated');
	const worker = page.context().serviceWorkers()[0];
	expect(worker).toBeDefined();
	return worker;
}

/** What the phone shows, instead of a real notification centre. */
async function recordNotifications(worker: Worker) {
	await worker.evaluate(() => {
		const scope = self as unknown as { shown: unknown[]; registration: ServiceWorkerRegistration };
		scope.shown = [];
		scope.registration.showNotification = async (title, options) => void scope.shown.push({ title, ...options });
	});
}

test('a push shows a notification; Remind me sets the alarm, a tap opens the event', async ({ browser }) => {
	const a = await as(browser, alice);
	const b = await as(browser, bob);
	const event = await createEvent(a, 'Choir');
	await b.goto('/lists');
	const worker = await serviceWorker(b);
	await recordNotifications(worker);

	const url = `/calendar/event/${event}`;
	const message = { title: 'Choir', body: 'added by Alice', url, tag: 't', remind: { label: 'Remind me', done: 'Reminder set', eventId: event, minutes: 60 } };
	const shown = await worker.evaluate(async (data) => {
		const work: Promise<unknown>[] = [];
		const push = Object.assign(new Event('push'), { data: { json: () => data }, waitUntil: (p: Promise<unknown>) => work.push(p) });
		self.dispatchEvent(push);
		self.dispatchEvent(Object.assign(new Event('push'), { data: null, waitUntil: (p: Promise<unknown>) => work.push(p) }));
		await Promise.all(work);
		return (self as unknown as { shown: { title: string; actions?: { title: string }[] }[] }).shown;
	}, message);
	expect(shown).toMatchObject([{ title: 'Choir', body: 'added by Alice', actions: [{ title: 'Remind me' }] }, { title: 'FamilyHub' }]);

	const click = (action: string) =>
		worker.evaluate(
			async ([data, action]) => {
				const work: Promise<unknown>[] = [];
				const notification = { data, close: () => undefined };
				self.dispatchEvent(Object.assign(new Event('notificationclick'), { notification, action, waitUntil: (p: Promise<unknown>) => work.push(p.catch(() => undefined)) }));
				await Promise.all(work);
			},
			[message, action] as const
		);
	await click('remind');
	const last = await worker.evaluate(() => (self as unknown as { shown: { body: string }[] }).shown.at(-1));
	expect(last?.body).toBe('Reminder set');

	// Focusing a window needs a real tap: check what the page does with the message it then gets.
	await b.evaluate((open) => navigator.serviceWorker.dispatchEvent(new MessageEvent('message', { data: { open } })), url);
	await expect(b.getByRole('heading', { name: 'Choir' })).toBeVisible();
	await expect(b.getByText('1 hour before')).toBeVisible();
});

test('the app admits when the server does not know this device', async ({ browser }) => {
	const a = await as(browser, alice);
	await fakePushService(a);
	await a.goto('/settings');
	await a.getByRole('button', { name: 'Turn on notifications' }).click();
	await expect(a.getByText('Notifications are on for this device.')).toBeVisible();

	await a.route('**/push/subscriptions', (r) => r.fulfill({ status: 502, contentType: 'text/html', body: 'bad gateway' }));
	await a.reload();
	await expect(a.getByText('couldn’t confirm', { exact: false })).toBeVisible();
	await expect(a.getByText('Notifications are on for this device.')).toHaveCount(0);
	await a.unroute('**/push/subscriptions');
	await a.getByRole('button', { name: 'Try again' }).click();
	await expect(a.getByText('Notifications are on for this device.')).toBeVisible();

	// No device takes the test: this one subscribes anew before giving up.
	let tests = 0;
	await a.route('**/push/test', (r) => r.fulfill({ json: { devices: tests++ } }));
	const renewed = a.waitForRequest((r) => tests === 1 && r.url().endsWith('/push/subscriptions'));
	await a.getByRole('button', { name: 'Send a test' }).click();
	await renewed;
	await expect(a.getByText('Sent to 1 device.')).toBeVisible();
});
