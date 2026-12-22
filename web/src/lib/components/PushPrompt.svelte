<script lang="ts">
	import { messageFor } from '#lib/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { push } from '#lib/push.svelte.js';

	/** Explains why reminders don't reach this device yet, and offers to fix it. Empty once they do. */
	let error = $state('');
	let busy = $state(false);

	async function enable() {
		error = '';
		busy = true;
		try {
			await push.enable();
		} catch (e) {
			error = messageFor(e);
		} finally {
			busy = false;
		}
	}
</script>

{#if push.state === 'off'}
	<div class="prompt">
		<p class="hint">{t('push.off')}</p>
		<button class="button small" type="button" onclick={enable} disabled={busy}>{t('push.enable')}</button>
	</div>
{:else if push.state === 'unconfirmed'}
	<div class="prompt">
		<p class="error" role="alert">{t('push.unconfirmed')}</p>
		<button class="button small" type="button" onclick={enable} disabled={busy}>{t('push.retry')}</button>
	</div>
{:else if push.state === 'loading'}
	<p class="hint">{t('push.checking')}</p>
{:else if push.state === 'denied'}
	<p class="hint">{t('push.denied')}</p>
{:else if push.state === 'install'}
	<p class="hint">{t('push.install')}</p>
{:else if push.state === 'unsupported'}
	<p class="hint">{t('push.unsupported')}</p>
{/if}
{#if error}<p class="error" role="alert">{error}</p>{/if}

<style>
	.prompt {
		display: grid;
		gap: 8px;
		justify-items: start;
	}

	p {
		margin: 0;
	}
</style>
