<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.js';
	import { session } from '#lib/session.svelte.js';
	import { pwa } from '#lib/pwa.svelte.js';
	import Icon from './Icon.svelte';
</script>

{#if session.status === 'expired'}
	<div class="banner" role="alert">
		<span>{t('session.expired')}</span>
		<!-- A full navigation lets the service worker hit the network and Access redirect to its login. -->
		<button class="button" onclick={() => location.reload()}>{t('session.signIn')}</button>
	</div>
{:else if session.status === 'offline'}
	<div class="banner" role="status">
		<Icon name="offline" size={20} />
		<span>{t('status.offline')}</span>
	</div>
{:else if pwa.updateReady}
	<div class="banner" role="status">
		<span>{t('update.available')}</span>
		<button class="button" onclick={() => location.reload()}>{t('update.reload')}</button>
	</div>
{/if}

<style>
	.banner {
		display: flex;
		align-items: center;
		gap: 12px;
		margin: 0 var(--space) var(--space);
		padding: 10px 14px;
		border-radius: var(--radius-small);
		background: var(--warning-bg);
		color: var(--warning-text);
		font-size: 14px;
	}

	.banner span {
		flex: 1;
	}

	.button {
		min-height: 32px;
		padding: 0 12px;
		font-size: 14px;
	}
</style>
