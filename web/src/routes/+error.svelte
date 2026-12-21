<script lang="ts">
	import { page } from '$app/state';
	import { t } from '#lib/i18n/index.svelte.js';
</script>

<section class="card crash">
	{#if page.status === 404}
		<h1>{t('crash.notFound')}</h1>
	{:else}
		<h1>{t('crash.title')}</h1>
		<p>{t('crash.text')}</p>
	{/if}
	<!-- Full page loads: the app starts afresh, with its latest version. -->
	<div class="actions">
		{#if page.status !== 404}<button class="button" onclick={() => location.reload()}>{t('crash.reload')}</button>{/if}
		<a class="button secondary" href="/" data-sveltekit-reload>{t('crash.home')}</a>
	</div>
	{#if page.error?.details}
		<details>
			<summary>{t('crash.details')}</summary>
			<pre>{page.error.details}</pre>
		</details>
	{/if}
</section>

<style>
	.crash {
		display: grid;
		gap: 12px;
		padding: var(--space);
	}

	h1 {
		font-size: 20px;
	}

	p {
		margin: 0;
	}

	pre {
		overflow-x: auto;
		font-size: 12px;
		white-space: pre-wrap;
		overflow-wrap: anywhere;
		user-select: all;
	}
</style>
