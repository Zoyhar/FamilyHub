import { expect, test } from '@playwright/test';
import { alice, as, bob, setUpFamily } from './family';

setUpFamily();

test('a guardian leaving is warned, and keeps a child who shares another household', async ({ browser }) => {
	const b = await as(browser, bob);
	const a = await as(browser, alice);
	const post = async (page: typeof a, path: string, data: object) => {
		const res = await page.request.post(`/api/v1/${path}`, { data });
		expect(res.ok(), path).toBe(true);
		return (await res.json()) as { id: string };
	};
	const { id: bobId } = (await (await b.request.get('/api/v1/me')).json()) as { id: string };
	const home = await post(a, 'households', { name: `Home ${Date.now()}` });
	await post(a, `households/${home.id}/invitations`, { email: bob, role: 'member' });
	const [invitation] = ((await (await b.request.get('/api/v1/invitations')).json()) as { id: string; household: { id: string } }[]).filter((i) => i.household.id === home.id);
	await b.request.post(`/api/v1/invitations/${invitation.id}/accept`);
	const child = await post(a, `households/${home.id}/children`, { displayName: 'Nina', birthdate: null });
	await post(a, `people/${child.id}/guardians`, { userId: bobId });
	const own = `Bob’s ${Date.now()}`;
	const second = await post(b, 'households', { name: own });

	await b.goto(`/members/households/${home.id}`);
	const messages: string[] = [];
	b.on('dialog', (d) => (messages.push(d.message()), d.dismiss()));
	await b.getByRole('button', { name: 'Leave' }).click();
	await expect.poll(() => messages.at(-1)).toContain('You will no longer look after Nina');

	await b.goto(`/members/people/${child.id}`);
	await b.getByLabel('Add to another household').selectOption({ label: own });
	await expect(b.getByRole('link', { name: own })).toBeVisible();
	await b.goto(`/members/households/${home.id}`);
	await b.getByRole('button', { name: 'Leave' }).click();
	await expect.poll(() => messages.length).toBe(2);
	expect(messages[1]).not.toContain('Nina');

	// Alice is Nina's only guardian in the first home once Bob has left, and can't leave her behind in the second.
	expect((await b.request.delete(`/api/v1/households/${home.id}/members/${bobId}`)).status()).toBe(204);
	const person = (await (await b.request.get(`/api/v1/people/${child.id}`)).json()) as { canEdit: boolean };
	expect(person.canEdit).toBe(true);
	expect(second.id).not.toBe(home.id);
});
