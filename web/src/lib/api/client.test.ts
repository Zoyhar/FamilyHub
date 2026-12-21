import { afterEach, describe, expect, it, vi } from 'vitest';
import { api, ApiError, AuthExpiredError, OfflineError } from './client';

const store = new Map<string, string>();
vi.stubGlobal('localStorage', {
	getItem: (k: string) => store.get(k) ?? null,
	setItem: (k: string, v: string) => void store.set(k, v)
});
const answer = (status: number, body: string) => vi.stubGlobal('fetch', async () => new Response(body, { status }));

afterEach(() => store.clear());

describe('answers that are not the server’s', () => {
	it('treats a gateway error as offline, and shows the cached copy', async () => {
		answer(200, '[{"id":"h"}]');
		await api.listHouseholds();
		for (const status of [502, 503, 530]) {
			answer(status, '<h1>Bad gateway</h1>');
			expect(await api.listHouseholds()).toEqual([{ id: 'h' }]);
			await expect(api.listGroups()).rejects.toBeInstanceOf(OfflineError);
		}
	});

	it('keeps the server’s own errors apart', async () => {
		answer(503, '{"code":"places_unavailable","message":"down"}');
		await expect(api.suggestPlaces('hall', 's', 'fr')).rejects.toMatchObject({ status: 503, code: 'places_unavailable' });
		answer(404, '{"code":"not_found","message":"not found"}');
		await expect(api.getPerson('p')).rejects.toBeInstanceOf(ApiError);
		answer(401, '');
		await expect(api.getPerson('p')).rejects.toBeInstanceOf(AuthExpiredError);
	});
});
