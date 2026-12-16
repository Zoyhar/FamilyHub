<script lang="ts">
	import { t, type MessageKey } from '#lib/i18n/index.svelte.js';
	import Icon, { type IconName } from './Icon.svelte';

	let {
		title,
		description,
		icon,
		color
	}: { title: MessageKey; description: MessageKey; icon: IconName; color: string } = $props();
</script>

<section class="card" style:--module-color={color}>
	<span class="icon"><Icon name={icon} size={32} /></span>
	<h1>{t(title)}</h1>
	<p>{t(description)}</p>
	<span class="badge">{t('module.comingSoon')}</span>
</section>

<style>
	section {
		display: grid;
		justify-items: center;
		gap: 8px;
		padding: 40px var(--space);
		text-align: center;
	}

	.icon {
		display: grid;
		place-items: center;
		width: 64px;
		height: 64px;
		border-radius: 18px;
		color: var(--module-color);
		background: color-mix(in srgb, var(--module-color) 14%, transparent);
	}

	h1 {
		font-size: 22px;
	}

	p {
		margin: 0;
		color: var(--text-muted);
	}

	.badge {
		margin-top: 8px;
		padding: 4px 10px;
		border-radius: 999px;
		background: var(--surface-muted);
		color: var(--text-muted);
		font-size: 12px;
		font-weight: 600;
	}
</style>
