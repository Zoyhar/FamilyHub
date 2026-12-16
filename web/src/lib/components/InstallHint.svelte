<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.js';
	import { pwa } from '#lib/pwa.svelte.js';
</script>

{#if pwa.showIosInstallHint}
	<aside class="card">
		<h2>{t('install.title')}</h2>
		<p>{t('install.ios')}</p>
		<button class="button secondary" onclick={() => pwa.dismissInstallHint()}>
			{t('install.dismiss')}
		</button>
	</aside>
{/if}

<style>
	aside {
		padding: var(--space);
		display: grid;
		gap: 8px;
		justify-items: start;
	}

	h2 {
		font-size: 16px;
	}

	p {
		margin: 0;
		color: var(--text-muted);
		font-size: 14px;
	}
</style>
