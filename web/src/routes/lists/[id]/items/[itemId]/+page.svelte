<script lang="ts">
	import { page } from '$app/state';
	import { t } from '#lib/i18n/index.svelte.js';
	import { listSync } from '#lib/lists/sync.svelte.js';
	import { people } from '#lib/people.svelte.js';
	import { session } from '#lib/session.svelte.js';
	import Feedback from '#lib/lists/Feedback.svelte';
	import SyncStatus from '#lib/lists/SyncStatus.svelte';

	const listId = $derived(page.params.id ?? '');
	const itemId = $derived(page.params.itemId ?? '');
	const list = $derived(listSync.view.get(listId));
	const item = $derived(list?.items.find((i) => i.id === itemId));
	const me = $derived(session.me?.id ?? '');
	const photos = $derived(list?.photos.filter((p) => p.itemId === itemId) ?? []);
	const comments = $derived(list?.comments.filter((c) => c.itemId === itemId) ?? []);
	const isRecipient = $derived(list?.kind === 'gift' && list.recipientId === me);

	$effect(() => {
		people.load();
	});
</script>

<a class="back" href="/lists/{listId}">‹ {list?.title ?? t('lists.title')}</a>

{#if list && item}
	<h1 class="page-title" class:done={item.checked || item.archived}>{item.text}</h1>
	<SyncStatus />

	{#if list.kind === 'gift'}
		<p class="hint">
			{isRecipient ? t('lists.giftOwnNotes') : t('lists.giftSecret', { name: people.nameOf(list.recipientId) || '?' })}
		</p>
	{/if}

	<Feedback
		{photos}
		{comments}
		canModerate={list.canManage}
		addPhoto={(p) => listSync.addPhoto({ listId: list.id, itemId }, p)}
		addComment={(text) => listSync.mutate({ type: 'addComment', targetId: crypto.randomUUID(), itemId, text })}
	/>
{:else if listSync.settled}
	<p class="error">{t('lists.itemGone')}</p>
{/if}

<style>
	.done {
		text-decoration: line-through;
		color: var(--text-muted);
	}
</style>
