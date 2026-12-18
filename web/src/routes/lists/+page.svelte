<script lang="ts">
	import { t, tp } from '#lib/i18n/index.svelte.js';
	import { listSync } from '#lib/lists/sync.svelte.js';
	import type { ListSnapshot } from '#lib/lists/apply.js';
	import { people } from '#lib/people.svelte.js';
	import Icon, { type IconName } from '#lib/components/Icon.svelte';
	import SyncStatus from '#lib/lists/SyncStatus.svelte';

	const icons: Record<ListSnapshot['kind'], IconName> = { todo: 'lists', shopping: 'cart', gift: 'gift' };

	const lists = $derived([...listSync.view.values()].sort((a, b) => a.title.localeCompare(b.title)));

	$effect(() => {
		people.load();
	});

	function summary(l: ListSnapshot): string {
		const items = l.items.filter((i) => !i.archived);
		if (l.kind === 'gift') {
			const who = l.recipientId ? people.nameOf(l.recipientId) : '';
			const count = tp('lists.wishCount', items.length);
			return who ? `${t('lists.forPerson', { name: who })} · ${count}` : count;
		}
		const done = items.filter((i) => i.checked).length;
		return done > 0 ? t('lists.progress', { done, total: items.length }) : tp('lists.itemCount', items.length);
	}
</script>

<div class="title-row">
	<h1 class="page-title">{t('lists.title')}</h1>
	<a class="button small" href="/lists/new">+ {t('lists.new')}</a>
</div>
<SyncStatus />

{#if lists.length > 0}
	<ul class="card list">
		{#each lists as l (l.id)}
			<li>
				<a class="row" href="/lists/{l.id}">
					<span class="icon kind-{l.kind}"><Icon name={icons[l.kind]} /></span>
					<span class="text">
						<strong>{l.title}</strong>
						<span>{t(`lists.kind.${l.kind}`)} · {summary(l)}</span>
					</span>
					<Icon name="chevron" size={18} />
				</a>
			</li>
		{/each}
	</ul>
{:else if listSync.ready}
	<p class="hint">{t('lists.empty')}</p>
{/if}

<style>
	.title-row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
	}

	.row {
		display: flex;
		align-items: center;
		gap: 12px;
		padding: 12px var(--space);
		min-height: 64px;
		color: var(--text-muted);
		text-decoration: none;
	}

	.icon {
		display: grid;
		place-items: center;
		flex: none;
		width: 40px;
		height: 40px;
		border-radius: 12px;
		color: var(--kind-color);
		background: color-mix(in srgb, var(--kind-color) 14%, transparent);
	}

	.kind-todo {
		--kind-color: var(--calendar);
	}

	.kind-shopping {
		--kind-color: var(--lists);
	}

	.kind-gift {
		--kind-color: var(--members);
	}

	.text {
		flex: 1;
		min-width: 0;
		display: grid;
		font-size: 13px;
	}

	.text strong {
		color: var(--text);
		font-size: 16px;
		font-weight: 600;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
</style>
