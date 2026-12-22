<script lang="ts">
	import { errorMessage, t, tp } from '#lib/i18n/index.svelte.js';
	import { listSync } from './sync.svelte.js';
</script>

{#if listSync.status === 'offline'}
	<p class="status" role="status">{t('lists.sync.offline')}</p>
{:else if listSync.status === 'error'}
	<p class="status warn" role="alert">{t('lists.sync.error')}</p>
{:else if listSync.pending > 0}
	<p class="status" role="status">{tp('lists.sync.pending', listSync.pending)}</p>
{/if}
{#if listSync.rejected > 0}
	<p class="status warn" role="alert">
		{t('lists.sync.rejected')} {listSync.rejectedCode ? errorMessage(listSync.rejectedCode) : ''}
		<button class="dismiss" onclick={() => (listSync.rejected = 0)} aria-label="OK">✕</button>
	</p>
{/if}

<style>
	.status {
		display: flex;
		align-items: center;
		gap: 8px;
		margin: 0;
		color: var(--text-muted);
		font-size: 13px;
	}

	.warn {
		color: var(--warning-text);
		background: var(--warning-bg);
		padding: 8px 12px;
		border-radius: var(--radius-small);
	}

	.dismiss {
		margin-left: auto;
		border: 0;
		background: transparent;
		color: inherit;
	}
</style>
