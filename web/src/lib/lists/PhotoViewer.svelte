<script lang="ts">
	import { photoUrl } from '#lib/api/client.js';
	import { i18n, t } from '#lib/i18n/index.svelte.js';
	import { people } from '#lib/people.svelte.js';
	import Icon from '#lib/components/Icon.svelte';
	import type { Photo } from './apply.js';
	import { listSync } from './sync.svelte.js';

	let {
		photos,
		index = $bindable(),
		canDelete,
		ondelete
	}: {
		photos: Photo[];
		index: number | null;
		canDelete: (p: Photo) => boolean;
		ondelete: (p: Photo) => void;
	} = $props();

	let dialog = $state<HTMLDialogElement>();
	let failed = $state(new Set<string>());

	const photo = $derived(index === null ? undefined : photos[index]);
	const thumb = $derived(photo ? listSync.thumbs.get(photo.id) : undefined);
	// A photo still on this device only exists as a thumbnail URL; others load at full size when online.
	const fullAvailable = $derived(!!photo && !listSync.unsent.has(photo.id) && !failed.has(photo.id));

	$effect(() => {
		if (!dialog) return;
		if (photo && !dialog.open) dialog.showModal();
		if (!photo && dialog.open) dialog.close();
	});

	function step(delta: number) {
		if (index === null || photos.length === 0) return;
		index = (index + delta + photos.length) % photos.length;
	}

	function onKey(event: KeyboardEvent) {
		if (event.key === 'ArrowLeft') step(-1);
		if (event.key === 'ArrowRight') step(1);
	}

	function formatDate(iso: string): string {
		return new Intl.DateTimeFormat(i18n.locale, { day: 'numeric', month: 'short', year: 'numeric' }).format(new Date(iso));
	}
</script>

<dialog bind:this={dialog} class="viewer" onclose={() => (index = null)} onkeydown={onKey} aria-label={t('lists.photos')}>
	{#if photo}
		<div class="bar">
			<span class="who">
				{t('lists.photoBy', { name: people.nameOf(photo.uploadedBy) || '?', date: formatDate(photo.createdAt) })}
			</span>
			{#if canDelete(photo)}
				<button class="icon-btn" onclick={() => ondelete(photo)}>{t('lists.deletePhoto')}</button>
			{/if}
			<button class="icon-btn" aria-label={t('lists.close')} onclick={() => (index = null)}><Icon name="close" /></button>
		</div>
		<div class="stage">
			{#if fullAvailable}
				<img
					src={photoUrl(photo.id)}
					alt=""
					width={photo.width}
					height={photo.height}
					style:background-image={thumb ? `url(${thumb})` : undefined}
					onerror={() => (failed = new Set(failed).add(photo.id))}
				/>
			{:else if thumb}
				<img src={thumb} alt="" width={photo.width} height={photo.height} />
				{#if !listSync.unsent.has(photo.id)}<p class="note">{t('lists.photoOffline')}</p>{/if}
			{/if}
		</div>
		{#if photos.length > 1}
			<div class="nav">
				<button class="icon-btn" aria-label={t('lists.previousPhoto')} onclick={() => step(-1)}>‹</button>
				<span>{(index ?? 0) + 1} / {photos.length}</span>
				<button class="icon-btn" aria-label={t('lists.nextPhoto')} onclick={() => step(1)}>›</button>
			</div>
		{/if}
	{/if}
</dialog>

<style>
	.viewer {
		width: 100vw;
		max-width: 100vw;
		height: 100dvh;
		max-height: 100dvh;
		margin: 0;
		padding: env(safe-area-inset-top) 0 env(safe-area-inset-bottom);
		border: 0;
		background: #000;
		color: #fff;
		display: none;
		flex-direction: column;
	}

	.viewer[open] {
		display: flex;
	}

	.viewer::backdrop {
		background: #000;
	}

	.bar,
	.nav {
		display: flex;
		align-items: center;
		gap: 8px;
		padding: 8px 12px;
	}

	.nav {
		justify-content: center;
		font-size: 14px;
	}

	.who {
		flex: 1;
		min-width: 0;
		font-size: 13px;
		opacity: 0.8;
	}

	.icon-btn {
		min-width: 44px;
		min-height: 44px;
		padding: 0 10px;
		border: 0;
		border-radius: 22px;
		background: rgb(255 255 255 / 12%);
		color: inherit;
		font: inherit;
		font-size: 14px;
	}

	.nav .icon-btn {
		font-size: 24px;
	}

	.stage {
		flex: 1;
		min-height: 0;
		display: grid;
		place-items: center;
		position: relative;
	}

	img {
		max-width: 100%;
		max-height: 100%;
		width: auto;
		height: auto;
		object-fit: contain;
		background-size: contain;
		background-repeat: no-repeat;
		background-position: center;
	}

	.note {
		position: absolute;
		bottom: 12px;
		margin: 0;
		padding: 6px 12px;
		border-radius: 14px;
		background: rgb(0 0 0 / 60%);
		font-size: 13px;
	}
</style>
