import { createServer, request } from 'node:http';
import type { AddressInfo } from 'node:net';
import { expect, test } from '@playwright/test';
import { alice, as, goOffline, setUpFamily } from './family';

setUpFamily();

/** Like Cloudflare Access: whatever comes without the session cookie is sent to a login page on another site. */
function accessGate(target: string) {
	return createServer((req, res) => {
		if (req.url === '/login') {
			res.writeHead(302, { Location: '/', 'Set-Cookie': 'CF_Authorization=test; Path=/; HttpOnly; SameSite=Lax' }).end();
			return;
		}
		if (!req.headers.cookie?.includes('CF_Authorization')) {
			res.writeHead(302, { Location: 'https://login.invalid/' }).end();
			return;
		}
		const upstream = request(new URL(req.url!, target), { method: req.method, headers: req.headers }, (answer) => {
			res.writeHead(answer.statusCode!, answer.headers);
			answer.pipe(res);
		});
		upstream.on('error', () => res.destroy());
		req.pipe(upstream);
	});
}

test('behind Cloudflare Access, the service worker installs and the app opens offline', async ({ browser, baseURL }) => {
	const gate = accessGate(baseURL!);
	await new Promise<void>((resolve) => gate.listen(0, '127.0.0.1', resolve));
	try {
		const page = await as(browser, alice);
		await page.goto(`http://localhost:${(gate.address() as AddressInfo).port}/login`);
		await expect(page.getByRole('link', { name: 'FamilyHub' })).toBeVisible();
		await goOffline(page);
		await page.reload();
		await expect(page.getByRole('link', { name: 'FamilyHub' })).toBeVisible();
		await page.context().close();
	} finally {
		gate.closeAllConnections();
		gate.close();
	}
});
