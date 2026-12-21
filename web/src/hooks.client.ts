import type { HandleClientError } from '@sveltejs/kit/hooks';
import { version } from '$app/env';

/** Turns a crash into something a family member can copy and send: see routes/+error.svelte. */
export const handleError: HandleClientError = ({ kind, error }) => {
	if (kind !== 'unknown') return; // e.g. an address that doesn't exist
	console.error(error);
	const stack = error instanceof Error ? (error.stack ?? String(error)) : String(error);
	return { details: `FamilyHub ${version} · ${location.pathname}${location.search}\n${navigator.userAgent}\n${stack.slice(0, 2000)}` };
};
