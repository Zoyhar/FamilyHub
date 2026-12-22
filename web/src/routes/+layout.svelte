<script lang="ts">
	import '../app.css';
	import { onMount } from 'svelte';
	import { i18n, t } from '#lib/i18n/index.svelte.js';
	import { session } from '#lib/session.svelte.js';
	import { pwa } from '#lib/pwa.svelte.js';
	import { goto } from '$app/navigation';
	import { push } from '#lib/push.svelte.js';
	import { listSync } from '#lib/lists/sync.svelte.js';
	import BottomNav from '#lib/components/BottomNav.svelte';
	import StatusBanner from '#lib/components/StatusBanner.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import type { LayoutProps } from './$types';

	let { children }: LayoutProps = $props();

	$effect(() => {
		document.documentElement.lang = i18n.locale;
	});

	// Lists work from the local copy, so they start as soon as the user is known, even offline.
	$effect(() => {
		if (session.me) listSync.start(session.me.id);
	});

	// Once per person signed in: the device may have belonged to someone else before.
	const userId = $derived(session.me?.id);
	$effect(() => {
		// Again when the connection is back: only the server can confirm.
		if (userId && session.status !== 'loading') void push.refresh();
	});

	// From the service worker, when a notification is tapped.
	function onMessage(event: MessageEvent) {
		if (event.data === 'sync') void listSync.sync();
		else if (typeof event.data?.open === 'string' && event.data.open.startsWith('/')) void goto(event.data.open);
	}

	onMount(() => {
		pwa.init();
		navigator.serviceWorker?.addEventListener('message', onMessage);
		session.load();
		const reload = () => session.load();
		window.addEventListener('online', reload);
		return () => {
			window.removeEventListener('online', reload);
			navigator.serviceWorker?.removeEventListener('message', onMessage);
		};
	});
</script>

<div class="shell">
	<header>
		<a class="brand" href="/">{t('app.name')}</a>
		<a class="settings" href="/settings" aria-label={t('nav.settings')}>
			<Icon name="settings" />
		</a>
	</header>
	<StatusBanner />
	<main>
		{#if session.status === 'notInvited'}
			<section class="card not-invited">
				<h1>{t('notInvited.title')}</h1>
				<p>{t('notInvited.text', { email: session.uninvitedEmail })}</p>
			</section>
		{:else}
			{@render children()}
		{/if}
	</main>
</div>
<BottomNav />

<style>
	.shell {
		max-width: 720px;
		margin: 0 auto;
		min-height: 100dvh;
		padding-top: env(safe-area-inset-top);
		padding-bottom: calc(var(--nav-height) + env(safe-area-inset-bottom) + var(--space));
	}

	header {
		display: flex;
		align-items: center;
		justify-content: space-between;
		padding: 12px var(--space);
	}

	.brand {
		font-weight: 700;
		font-size: 18px;
		text-decoration: none;
		color: var(--accent);
		letter-spacing: -0.01em;
	}

	.settings {
		display: grid;
		place-items: center;
		width: 40px;
		height: 40px;
		border-radius: 50%;
		color: var(--text-muted);
	}

	.not-invited {
		display: grid;
		gap: 8px;
		padding: var(--space);
	}

	.not-invited h1 {
		font-size: 20px;
	}

	.not-invited p {
		margin: 0;
		color: var(--text-muted);
	}

	main {
		padding: 0 var(--space);
		display: grid;
		/* Long words and wide rows shrink or wrap instead of widening the page. */
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space);
	}
</style>
