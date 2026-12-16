<script lang="ts">
	import { canShare, copy, shareOrCopy } from '#lib/share.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Icon from './Icon.svelte';

	/** A ready-to-send message with a share button (system share sheet) and a copy button. */
	let { intro, message }: { intro: string; message: string } = $props();

	let copied = $state(false);

	async function share() {
		copied = (await shareOrCopy(message, 'FamilyHub')) === 'copied';
	}

	async function copyMessage() {
		copied = (await copy(message)) === 'copied';
	}
</script>

<div class="share" role="status">
	<p>{intro}</p>
	<code>{message}</code>
	<div class="actions">
		{#if canShare()}
			<button class="button small" type="button" onclick={share}>
				<Icon name="share" size={16} />
				{t('common.share')}
			</button>
		{/if}
		<button class="button secondary small" type="button" onclick={copyMessage}>
			{copied ? t('household.inviteCopied') : t('household.inviteCopy')}
		</button>
	</div>
</div>

<style>
	.share {
		display: grid;
		gap: 8px;
		padding: 12px;
		border-radius: var(--radius-small);
		background: var(--surface-muted);
		font-size: 14px;
	}

	p {
		margin: 0;
	}

	code {
		font-family: inherit;
		color: var(--text-muted);
		overflow-wrap: anywhere;
	}
</style>
