<script lang="ts">
	import { i18n, t, type MessageKey } from '#lib/i18n/index.svelte.js';
	import { session } from '#lib/session.svelte.js';
	import Icon, { type IconName } from '#lib/components/Icon.svelte';
	import InstallHint from '#lib/components/InstallHint.svelte';

	const modules: { href: string; icon: IconName; title: MessageKey; description: MessageKey; color: string }[] = [
		{ href: '/calendar', icon: 'calendar', title: 'nav.calendar', description: 'module.calendar.description', color: 'var(--calendar)' },
		{ href: '/lists', icon: 'lists', title: 'nav.lists', description: 'module.lists.description', color: 'var(--lists)' },
		{ href: '/members', icon: 'members', title: 'nav.members', description: 'module.members.description', color: 'var(--members)' }
	];

	const now = new Date();
	const hour = now.getHours();
	const greetingKey: MessageKey =
		hour >= 5 && hour < 12 ? 'greeting.morning' : hour < 18 && hour >= 12 ? 'greeting.afternoon' : 'greeting.evening';

	const firstName = $derived(session.me?.displayName.split(' ')[0] ?? '');
	const today = $derived(
		new Intl.DateTimeFormat(i18n.locale, { weekday: 'long', day: 'numeric', month: 'long' }).format(now)
	);
</script>

<section class="hello">
	<p class="date">{today}</p>
	<h1>{firstName ? t(greetingKey, { name: firstName }) : t('greeting.anonymous')}</h1>
	<p class="tagline">{t('app.tagline')}</p>
</section>

<InstallHint />

<section class="modules">
	{#each modules as module (module.href)}
		<a class="card module" href={module.href} style:--module-color={module.color}>
			<span class="icon"><Icon name={module.icon} /></span>
			<span class="text">
				<strong>{t(module.title)}</strong>
				<span>{t(module.description)}</span>
			</span>
			<Icon name="chevron" size={20} />
		</a>
	{/each}
</section>

<style>
	.hello {
		padding: 8px 0 4px;
	}

	.date {
		margin: 0 0 4px;
		color: var(--text-muted);
		font-size: 14px;
	}

	.date::first-letter {
		text-transform: uppercase;
	}

	h1 {
		font-size: 28px;
		letter-spacing: -0.02em;
	}

	.tagline {
		margin: 6px 0 0;
		color: var(--text-muted);
	}

	.modules {
		display: grid;
		gap: 12px;
	}

	.module {
		display: flex;
		align-items: center;
		gap: 14px;
		padding: 14px var(--space);
		text-decoration: none;
		color: var(--text-muted);
	}

	.icon {
		display: grid;
		place-items: center;
		flex: none;
		width: 44px;
		height: 44px;
		border-radius: 12px;
		color: var(--module-color);
		background: color-mix(in srgb, var(--module-color) 14%, transparent);
	}

	.text {
		flex: 1;
		display: grid;
		gap: 2px;
		font-size: 14px;
	}

	.text strong {
		color: var(--text);
		font-size: 16px;
	}
</style>
