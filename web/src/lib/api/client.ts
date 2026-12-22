import type { components } from './schema';

type Schemas = components['schemas'];
export type Me = Schemas['Me'];
export type ProfileUpdate = Schemas['ProfileUpdate'];
export type Person = Schemas['Person'];
export type RemovalPreview = Schemas['RemovalPreview'];
export type PersonSummary = Schemas['PersonSummary'];
export type Member = Schemas['Member'];
export type Principal = Schemas['Principal'];
export type Household = Schemas['Household'];
export type HouseholdSummary = Schemas['HouseholdSummary'];
export type Group = Schemas['Group'];
export type GroupSummary = Schemas['GroupSummary'];
export type Invitation = Schemas['Invitation'];
export type Role = Schemas['Role'];
export type RelationType = Schemas['RelationType'];
export type ApiErrorBody = Schemas['Error'];
export type SyncRequest = Schemas['SyncRequest'];
export type SyncResponse = Schemas['SyncResponse'];
export type Photo = Schemas['Photo'];
export type Comment = Schemas['Comment'];
export type UploadedPhoto = Schemas['UploadedPhoto'];
export type Place = Schemas['Place'];
export type PlaceSuggestion = Schemas['PlaceSuggestion'];
export type PlaceSuggestions = Schemas['PlaceSuggestions'];
export type NotificationSettings = Schemas['NotificationSettings'];

const BASE = '/api/v1';
const CACHE_FAMILY = 'familyhub.cache';
/** Number it (`${CACHE_FAMILY}2:`) when the shape of a cached answer changes; stored.test.ts tells when. */
const CACHE_PREFIX = `${CACHE_FAMILY}:`;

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

	get code(): string | undefined {
		return this.body?.code;
	}
}

type Listener = () => void;
const authExpiredListeners = new Set<Listener>();

export function onAuthExpired(listener: Listener): () => void {
	authExpiredListeners.add(listener);
	return () => authExpiredListeners.delete(listener);
}

async function send(method: string, path: string, body?: BodyInit, headers: Record<string, string> = {}): Promise<Response> {
	let response: Response;
	try {
		response = await fetch(BASE + path, {
			method,
			credentials: 'same-origin',
			redirect: 'manual',
			headers: { Accept: 'application/json', ...headers },
			body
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
		// Not our server's answer: Cloudflare reports that the tunnel or the NAS is down.
		if (response.status >= 500 && !errorBody?.code) throw new OfflineError();
		throw new ApiError(response.status, errorBody);
	}
	return response;
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
	const response =
		body === undefined
			? await send(method, path)
			: await send(method, path, JSON.stringify(body), { 'Content-Type': 'application/json' });
	if (response.status === 204) return undefined as T;
	return (await response.json()) as T;
}

function readCache<T>(path: string): T | undefined {
	try {
		const raw = localStorage.getItem(CACHE_PREFIX + path);
		return raw ? (JSON.parse(raw) as T) : undefined;
	} catch {
		return undefined;
	}
}

function writeCache(path: string, value: unknown): void {
	try {
		localStorage.setItem(CACHE_PREFIX + path, JSON.stringify(value));
	} catch {
		// Quota or private mode: offline reads simply won't have this entry.
	}
}

/** GET that falls back to the last successful response when offline. */
async function cachedGet<T>(path: string): Promise<T> {
	try {
		const value = await request<T>('GET', path);
		writeCache(path, value);
		return value;
	} catch (error) {
		const cached = error instanceof OfflineError ? readCache<T>(path) : undefined;
		if (cached !== undefined) return cached;
		throw error;
	}
}

export function clearCache(): void {
	try {
		for (const key of Object.keys(localStorage)) {
			if (key.startsWith(CACHE_FAMILY)) localStorage.removeItem(key);
		}
	} catch {
		// Nothing cached.
	}
}

export const api = {
	getMe: () => request<Me>('GET', '/me'),
	updateMe: (update: ProfileUpdate) => request<Me>('PATCH', '/me', update),

	listHouseholds: () => cachedGet<HouseholdSummary[]>('/households'),
	createHousehold: (name: string) => request<Household>('POST', '/households', { name }),
	getHousehold: (id: string) => cachedGet<Household>(`/households/${id}`),
	renameHousehold: (id: string, name: string) => request<Household>('PATCH', `/households/${id}`, { name }),
	setMemberRole: (id: string, userId: string, role: Role) =>
		request<Household>('PATCH', `/households/${id}/members/${userId}`, { role }),
	previewRemoval: (id: string, userId: string) => request<RemovalPreview>('GET', `/households/${id}/members/${userId}/removal`),
	addChildToHousehold: (id: string, childId: string) => request<Person>('PUT', `/households/${id}/children/${childId}`),
	removeMember: (id: string, userId: string) => request<void>('DELETE', `/households/${id}/members/${userId}`),
	createChild: (id: string, displayName: string, birthdate: string | null) =>
		request<Person>('POST', `/households/${id}/children`, { displayName, birthdate }),
	invite: (id: string, email: string, role: Role, userId?: string) =>
		request<Invitation>('POST', `/households/${id}/invitations`, { email, role, userId }),

	myInvitations: () => request<Invitation[]>('GET', '/invitations'),
	acceptInvitation: (id: string) => request<Household>('POST', `/invitations/${id}/accept`),
	declineInvitation: (id: string) => request<void>('POST', `/invitations/${id}/decline`),
	revokeInvitation: (id: string) => request<void>('DELETE', `/invitations/${id}`),

	listGroups: () => cachedGet<GroupSummary[]>('/groups'),
	createGroup: (name: string, memberIds: string[]) => request<Group>('POST', '/groups', { name, memberIds }),
	getGroup: (id: string) => cachedGet<Group>(`/groups/${id}`),
	renameGroup: (id: string, name: string) => request<Group>('PATCH', `/groups/${id}`, { name }),
	deleteGroup: (id: string) => request<void>('DELETE', `/groups/${id}`),
	addGroupMember: (id: string, userId: string) => request<Group>('POST', `/groups/${id}/members`, { userId }),
	removeGroupMember: (id: string, userId: string) => request<void>('DELETE', `/groups/${id}/members/${userId}`),

	listPeople: () => cachedGet<Person[]>('/people'),
	getPerson: (id: string) => cachedGet<Person>(`/people/${id}`),
	updatePerson: (id: string, update: ProfileUpdate) => request<Person>('PATCH', `/people/${id}`, update),
	setRelation: (id: string, type: RelationType) => request<Person>('PUT', `/people/${id}/relation`, { type }),
	clearRelation: (id: string) => request<void>('DELETE', `/people/${id}/relation`),
	addGuardian: (id: string, userId: string) => request<Person>('POST', `/people/${id}/guardians`, { userId }),

	suggestPlaces: (q: string, session: string, lang: string) =>
		request<PlaceSuggestions>('GET', `/places/suggestions?${new URLSearchParams({ q, session, lang })}`),
	placeDetails: (id: string, session: string, lang: string) =>
		request<Place>('GET', `/places/details?${new URLSearchParams({ id, session, lang })}`),

	getNotificationSettings: () => cachedGet<NotificationSettings>('/notifications/settings'),
	updateNotificationSettings: (s: NotificationSettings) => request<NotificationSettings>('PUT', '/notifications/settings', s),
	pushKey: () => request<{ publicKey: string }>('GET', '/push/key'),
	savePush: (s: Schemas['PushSubscription']) => request<void>('POST', '/push/subscriptions', s),
	removePush: (endpoint: string) => request<void>('POST', '/push/subscriptions/remove', { endpoint }),
	testPush: () => request<{ devices: number }>('POST', '/push/test'),

	sync: (body: SyncRequest) => request<SyncResponse>('POST', '/sync', body),

	/** Form fields itemId or eventId (+ recurrenceId), width, height and the JPEG files photo and thumb; replays are no-ops. */
	uploadPhoto: async (id: string, form: FormData) =>
		(await (await send('PUT', `/photos/${encodeURIComponent(id)}`, form)).json()) as UploadedPhoto,
	photoThumb: async (id: string) =>
		(await send('GET', `/photos/${encodeURIComponent(id)}?size=thumb`, undefined, { Accept: 'image/jpeg' })).blob()
};

/** Address of a full-size photo, for an <img> shown while online. */
export function photoUrl(id: string): string {
	return `${BASE}/photos/${encodeURIComponent(id)}`;
}
