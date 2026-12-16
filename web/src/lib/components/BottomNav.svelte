<script lang="ts">
	import { page } from '$app/state';
	import { t, type MessageKey } from '#lib/i18n/index.svelte.js';
	import Icon, { type IconName } from './Icon.svelte';

	const items: { href: string; icon: IconName; label: MessageKey }[] = [
		{ href: '/', icon: 'home', label: 'nav.home' },
		{ href: '/calendar', icon: 'calendar', label: 'nav.calendar' },
		{ href: '/lists', icon: 'lists', label: 'nav.lists' },
		{ href: '/members', icon: 'members', label: 'nav.members' }
	];

	const isActive = (href: string) =>
		href === '/' ? page.url.pathname === '/' : page.url.pathname.startsWith(href);
</script>

<nav aria-label="Main">
	{#each items as item (item.href)}
		<a href={item.href} aria-current={isActive(item.href) ? 'page' : undefined}>
			<Icon name={item.icon} />
			<span>{t(item.label)}</span>
		</a>
	{/each}
</nav>

<style>
	nav {
		position: fixed;
		inset: auto 0 0 0;
		display: grid;
		grid-template-columns: repeat(4, 1fr);
		height: calc(var(--nav-height) + env(safe-area-inset-bottom));
		padding-bottom: env(safe-area-inset-bottom);
		background: color-mix(in srgb, var(--surface) 92%, transparent);
		backdrop-filter: blur(12px);
		border-top: 1px solid var(--border);
		z-index: 10;
	}

	a {
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: 2px;
		color: var(--text-muted);
		text-decoration: none;
		font-size: 12px;
		font-weight: 500;
	}

	a[aria-current='page'] {
		color: var(--accent);
	}
</style>
