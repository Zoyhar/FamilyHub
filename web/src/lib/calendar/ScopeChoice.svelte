<script lang="ts" module>
	export type Scope = 'this' | 'following' | 'all';
</script>

<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.js';

	let {
		question,
		scopes,
		onchoose,
		oncancel
	}: { question: string; scopes: Scope[]; onchoose: (s: Scope) => void; oncancel: () => void } = $props();
</script>

<div class="card sheet" role="dialog" aria-label={question}>
	<p>{question}</p>
	{#each scopes as s (s)}
		<button class="button secondary" onclick={() => onchoose(s)}>{t(`calendar.scope.${s}`)}</button>
	{/each}
	<button class="button secondary cancel" onclick={oncancel}>{t('common.cancel')}</button>
</div>

<style>
	.sheet {
		display: grid;
		gap: 8px;
		padding: var(--space);
	}

	p {
		margin: 0 0 4px;
		font-weight: 600;
	}

	.cancel {
		background: transparent;
	}
</style>
