import { self } from '$app/service-worker';
import { assets, immutable } from '$app/manifest';
import { version } from '$app/env';

const CACHE = `familyhub-${version}`;
const SHELL = '/';
const NAVIGATION_TIMEOUT_MS = 4000;

const immutablePaths = new Set(immutable.map((file) => new URL(file.path, self.location.href).pathname));
const assetPaths = new Set(assets.map((file) => new URL(file.path, self.location.href).pathname));

self.addEventListener('install', (event) => {
	event.waitUntil(
		(async () => {
			const cache = await caches.open(CACHE);
			await cache.addAll([SHELL, ...immutablePaths, ...assetPaths]);
			await self.skipWaiting();
		})()
	);
});

self.addEventListener('activate', (event) => {
	event.waitUntil(
		(async () => {
			for (const key of await caches.keys()) {
				if (key !== CACHE) await caches.delete(key);
			}
			await self.clients.claim();
		})()
	);
});

// A page that was loading while this worker activated missed the claim above; see lib/pwa.svelte.ts.
self.addEventListener('message', (event) => {
	if (event.data === 'claim') event.waitUntil(self.clients.claim());
});

self.addEventListener('fetch', (event) => {
	const request = event.request;
	if (request.method !== 'GET') return;

	const url = new URL(request.url);
	// API calls go straight to the network so the app sees real auth and offline errors.
	if (url.origin !== self.location.origin || url.pathname.startsWith('/api/')) return;

	if (request.mode === 'navigate') {
		event.respondWith(navigate(request));
	} else if (immutablePaths.has(url.pathname) || assetPaths.has(url.pathname)) {
		event.respondWith(cacheFirst(request));
	}
});

/**
 * Network first, so an expired Cloudflare Access session can redirect the page to its login,
 * with the cached shell as fallback when the network is down or too slow.
 */
async function navigate(request: Request): Promise<Response> {
	const cache = await caches.open(CACHE);
	try {
		const response = await withTimeout(fetch(request), NAVIGATION_TIMEOUT_MS);
		if (response.ok && response.type === 'basic') {
			await cache.put(SHELL, response.clone());
		}
		return response;
	} catch {
		return (await cache.match(SHELL)) ?? new Response('Offline', { status: 503 });
	}
}

async function cacheFirst(request: Request): Promise<Response> {
	const cache = await caches.open(CACHE);
	const cached = await cache.match(request);
	if (cached) return cached;
	const response = await fetch(request);
	if (response.ok) await cache.put(request, response.clone());
	return response;
}

function withTimeout<T>(promise: Promise<T>, ms: number): Promise<T> {
	return new Promise((resolve, reject) => {
		const timer = setTimeout(() => reject(new Error('timeout')), ms);
		promise.then(
			(value) => {
				clearTimeout(timer);
				resolve(value);
			},
			(error: unknown) => {
				clearTimeout(timer);
				reject(error);
			}
		);
	});
}
