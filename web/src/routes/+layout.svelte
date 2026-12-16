<script lang="ts">
	import '../app.css';
	import { onMount } from 'svelte';
	import { i18n, t } from '#lib/i18n/index.svelte.js';
	import { session } from '#lib/session.svelte.js';
	import { pwa } from '#lib/pwa.svelte.js';
	import BottomNav from '#lib/components/BottomNav.svelte';
	import StatusBanner from '#lib/components/StatusBanner.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import type { LayoutProps } from './$types';

	let { children }: LayoutProps = $props();

	$effect(() => {
		document.documentElement.lang = i18n.locale;
	});

	onMount(() => {
		pwa.init();
		session.load();
		const reload = () => session.load();
		window.addEventListener('online', reload);
		return () => window.removeEventListener('online', reload);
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
		{@render children()}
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

	main {
		padding: 0 var(--space);
		display: grid;
		gap: var(--space);
	}
</style>
