<script lang="ts">
	import { page } from '$app/state';
	import { i18n, t, tp } from '#lib/i18n/index.svelte.js';
	import type { Comment, Photo } from '#lib/lists/apply.js';
	import { preparePhoto, UnsupportedImageError } from '#lib/lists/images.js';
	import { listSync } from '#lib/lists/sync.svelte.js';
	import { people } from '#lib/people.svelte.js';
	import { session } from '#lib/session.svelte.js';
	import Avatar from '#lib/components/Avatar.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import PhotoViewer from '#lib/lists/PhotoViewer.svelte';
	import SyncStatus from '#lib/lists/SyncStatus.svelte';

	const MAX_PHOTOS = 20;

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

	// --- Photos -------------------------------------------------------------------------------

	let viewing = $state<number | null>(null);
	let preparing = $state(false);
	let photoError = $state('');

	async function addPhotos(event: Event) {
		const input = event.currentTarget as HTMLInputElement;
		const files = [...(input.files ?? [])];
		input.value = '';
		if (!list) return;
		photoError = '';
		const room = MAX_PHOTOS - photos.length;
		if (files.length > room) photoError = t('lists.photoLimit', { max: MAX_PHOTOS });
		preparing = true;
		try {
			for (const file of files.slice(0, Math.max(0, room))) {
				await listSync.addPhoto(list.id, itemId, await preparePhoto(file));
			}
		} catch (error) {
			photoError = error instanceof UnsupportedImageError ? t('lists.photoUnsupported') : String(error);
		} finally {
			preparing = false;
		}
	}

	const canDeletePhoto = (p: Photo) => p.uploadedBy === me || !!list?.canManage;

	function deletePhoto(p: Photo) {
		if (!confirm(t('lists.confirmDeletePhoto'))) return;
		viewing = null;
		void listSync.deletePhoto(p.id);
	}

	// --- Comments -----------------------------------------------------------------------------

	let draft = $state('');
	let editing = $state<string | null>(null);
	let editText = $state('');

	function send(event: SubmitEvent) {
		event.preventDefault();
		const text = draft.trim();
		if (!text) return;
		listSync.mutate({ type: 'addComment', targetId: crypto.randomUUID(), itemId, text });
		draft = '';
	}

	function startEdit(c: Comment) {
		editing = c.id;
		editText = c.text;
	}

	function saveEdit(event: SubmitEvent, c: Comment) {
		event.preventDefault();
		const text = editText.trim();
		if (text && text !== c.text) listSync.mutate({ type: 'editComment', targetId: c.id, text });
		editing = null;
	}

	function deleteComment(c: Comment) {
		if (confirm(t('lists.confirmDeleteComment'))) listSync.mutate({ type: 'deleteComment', targetId: c.id });
	}

	function formatTime(iso: string): string {
		return new Intl.DateTimeFormat(i18n.locale, { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }).format(
			new Date(iso)
		);
	}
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

	<section class="section" aria-labelledby="photos-title">
		<div class="section-head">
			<h2 id="photos-title">{t('lists.photos')}</h2>
			{#if photos.length < MAX_PHOTOS}
				<label class="button small secondary add-photo" aria-disabled={preparing}>
					<Icon name="camera" size={18} />
					{t('lists.addPhoto')}
					<input type="file" accept="image/*" multiple onchange={addPhotos} disabled={preparing} />
				</label>
			{/if}
		</div>
		{#if preparing}<p class="hint" role="status">{t('lists.preparingPhoto')}</p>{/if}
		{#if photoError}<p class="error" role="alert">{photoError}</p>{/if}
		{#if photos.length > 0}
			<ul class="grid">
				{#each photos as p, i (p.id)}
					{@const url = listSync.thumbs.get(p.id)}
					<li>
						<button class="thumb" onclick={() => (viewing = i)} aria-label={t('lists.openPhoto', { index: i + 1 })}>
							{#if url}<img src={url} alt="" />{/if}
							{#if listSync.unsent.has(p.id)}
								<span class="unsent" title={t('lists.photoUnsent')}><Icon name="upload" size={16} /></span>
							{/if}
						</button>
					</li>
				{/each}
			</ul>
		{/if}
	</section>

	<section class="section" aria-labelledby="comments-title">
		<h2 id="comments-title">{t('lists.comments')}</h2>
		{#if comments.length === 0}
			<p class="hint">{t('lists.noComments')}</p>
		{:else}
			<ul class="card list comments">
				{#each comments as c (c.id)}
					<li class="comment">
						<Avatar id={c.authorId} name={people.nameOf(c.authorId) || '?'} size={32} />
						<div class="body">
							<p class="meta">
								<strong>{people.nameOf(c.authorId) || '?'}</strong>
								<span>{formatTime(c.createdAt)}{c.editedAt ? ` · ${t('lists.edited')}` : ''}</span>
							</p>
							{#if editing === c.id}
								<form class="compose" onsubmit={(e) => saveEdit(e, c)}>
									<textarea bind:value={editText} rows="2" maxlength="2000" aria-label={t('lists.edit')}></textarea>
									<div class="actions">
										<button class="button small" type="submit">{t('common.save')}</button>
										<button class="button small secondary" type="button" onclick={() => (editing = null)}>{t('common.cancel')}</button>
									</div>
								</form>
							{:else}
								<p class="text">{c.text}</p>
								{#if c.authorId === me || list.canManage}
									<div class="comment-actions">
										{#if c.authorId === me}
											<button class="link" onclick={() => startEdit(c)}>{t('lists.edit')}</button>
										{/if}
										<button class="link" onclick={() => deleteComment(c)}>{t('lists.deleteComment')}</button>
									</div>
								{/if}
							{/if}
						</div>
					</li>
				{/each}
			</ul>
		{/if}
		<form class="compose new" onsubmit={send}>
			<textarea bind:value={draft} rows="2" maxlength="2000" placeholder={t('lists.commentPlaceholder')} aria-label={t('lists.commentPlaceholder')}></textarea>
			<button class="button" type="submit" disabled={!draft.trim()}>{t('lists.send')}</button>
		</form>
	</section>

	<PhotoViewer {photos} bind:index={viewing} canDelete={canDeletePhoto} ondelete={deletePhoto} />
{:else if listSync.ready}
	<p class="error">{t('lists.itemGone')}</p>
{/if}

<style>
	.done {
		text-decoration: line-through;
		color: var(--text-muted);
	}

	h2 {
		margin: 0;
		font-size: 17px;
	}

	.section-head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
	}

	.add-photo {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		cursor: pointer;
	}

	.add-photo input {
		position: absolute;
		width: 1px;
		height: 1px;
		opacity: 0;
	}

	.add-photo:has(input:focus-visible) {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}

	.grid {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(96px, 1fr));
		gap: 6px;
		margin: 0;
		padding: 0;
		list-style: none;
	}

	.thumb {
		position: relative;
		display: block;
		width: 100%;
		aspect-ratio: 1;
		padding: 0;
		border: 0;
		border-radius: var(--radius-small);
		overflow: hidden;
		background: var(--border);
	}

	.thumb img {
		width: 100%;
		height: 100%;
		object-fit: cover;
	}

	.unsent {
		position: absolute;
		right: 4px;
		bottom: 4px;
		display: grid;
		place-items: center;
		width: 24px;
		height: 24px;
		border-radius: 50%;
		background: rgb(0 0 0 / 55%);
		color: #fff;
	}

	.comment {
		display: flex;
		gap: 10px;
		padding: 12px var(--space);
	}

	.body {
		flex: 1;
		min-width: 0;
	}

	.meta {
		display: flex;
		flex-wrap: wrap;
		gap: 0 8px;
		margin: 0;
		font-size: 13px;
		color: var(--text-muted);
	}

	.meta strong {
		color: var(--text);
	}

	.text {
		margin: 2px 0 0;
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}

	.comment-actions {
		display: flex;
		gap: 16px;
		margin-top: 4px;
	}

	.link {
		min-height: 32px;
		padding: 0;
		border: 0;
		background: transparent;
		color: var(--text-muted);
		font: inherit;
		font-size: 13px;
	}

	.compose {
		display: grid;
		gap: 8px;
	}

	.compose.new {
		grid-template-columns: 1fr auto;
		align-items: end;
	}

	textarea {
		font: inherit;
		min-height: 44px;
		padding: 10px 12px;
		border-radius: var(--radius-small);
		border: 1px solid var(--border);
		background: var(--surface);
		color: var(--text);
		resize: vertical;
	}
</style>
