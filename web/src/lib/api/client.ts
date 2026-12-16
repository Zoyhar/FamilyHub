import type { components } from './schema';

export type Me = components['schemas']['Me'];
export type MeUpdate = components['schemas']['MeUpdate'];
export type ApiErrorBody = components['schemas']['Error'];

const BASE = '/api/v1';

/** Cloudflare Access session expired: the edge answered with a redirect to its login page. */
export class AuthExpiredError extends Error {
	constructor() {
		super('authentication expired');
	}
}

export class OfflineError extends Error {
	constructor() {
		super('network unavailable');
	}
}

export class ApiError extends Error {
	constructor(
		readonly status: number,
		readonly body: ApiErrorBody | null
	) {
		super(body?.message ?? `HTTP ${status}`);
	}
}

type Listener = () => void;
const authExpiredListeners = new Set<Listener>();

export function onAuthExpired(listener: Listener): () => void {
	authExpiredListeners.add(listener);
	return () => authExpiredListeners.delete(listener);
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
	let response: Response;
	try {
		response = await fetch(BASE + path, {
			method,
			credentials: 'same-origin',
			// Access redirects expired sessions to another origin; following it would only yield a CORS error.
			redirect: 'manual',
			headers: {
				Accept: 'application/json',
				...(body === undefined ? {} : { 'Content-Type': 'application/json' })
			},
			body: body === undefined ? undefined : JSON.stringify(body)
		});
	} catch {
		throw new OfflineError();
	}

	if (response.type === 'opaqueredirect' || response.status === 401) {
		authExpiredListeners.forEach((listener) => listener());
		throw new AuthExpiredError();
	}
	if (!response.ok) {
		const errorBody = (await response.json().catch(() => null)) as ApiErrorBody | null;
		throw new ApiError(response.status, errorBody);
	}
	return (await response.json()) as T;
}

export const api = {
	getMe: () => request<Me>('GET', '/me'),
	updateMe: (update: MeUpdate) => request<Me>('PATCH', '/me', update)
};
