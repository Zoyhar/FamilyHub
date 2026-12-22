<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import type { Principal } from '#lib/api/client.js';
	import { i18n, t, tp } from '#lib/i18n/index.svelte.js';
	import type { ListItem } from '#lib/lists/apply.js';
	import { today as localToday } from '#lib/calendar/time.js';
	import { compareItems, positionBetween } from '#lib/lists/positions.js';
	import { listSync } from '#lib/lists/sync.svelte.js';
	import { people } from '#lib/people.svelte.js';
	import { session } from '#lib/session.svelte.js';
	import AudiencePicker from '#lib/components/AudiencePicker.svelte';
	import Avatar from '#lib/components/Avatar.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import SyncStatus from '#lib/lists/SyncStatus.svelte';

	const id = $derived(page.params.id ?? '');
	const list = $derived(listSync.view.get(id));
	const me = $derived(session.me?.id ?? '');

	const isGift = $derived(list?.kind === 'gift');
	const isTodo = $derived(list?.kind === 'todo');
	const reservedBy = $derived(new Map(list?.reservations.map((r) => [r.itemId, r.reservedBy]) ?? []));
	const sorted = $derived(list ? [...list.items].sort(compareItems) : []);
	const open = $derived(sorted.filter((i) => !i.archived && (isGift || !i.checked)));
	const ticked = $derived(isGift ? [] : sorted.filter((i) => i.checked));
	const archived = $derived(sorted.filter((i) => i.archived));
	const commentCounts = $derived(countBy(list?.comments ?? []));
	const photoCounts = $derived(countBy(list?.photos ?? []));
	const assignable = $derived(people.list.filter((p) => p.id !== me));
	const today = localToday();

	$effect(() => {
		people.load();
	});

	function countBy(entries: { itemId: string }[]): Map<string, number> {
		const counts = new Map<string, number>();
		for (const e of entries) counts.set(e.itemId, (counts.get(e.itemId) ?? 0) + 1);
		return counts;
	}

	// --- Adding and editing -------------------------------------------------------------------

	let newText = $state('');
	let editing = $state<string | null>(null);
	let editText = $state('');
	let editAssignee = $state('');
	let editDue = $state('');

	function add(event: SubmitEvent) {
		event.preventDefault();
		const text = newText.trim();
		if (!text || !list) return;
		const last = sorted.length > 0 ? sorted[sorted.length - 1].position : null;
		listSync.mutate({ type: 'createItem', targetId: crypto.randomUUID(), listId: list.id, text, position: positionBetween(last, null) });
		newText = '';
	}

	function toggle(item: ListItem) {
		listSync.mutate({ type: 'updateItem', targetId: item.id, checked: !item.checked });
	}

	function startEdit(item: ListItem) {
		if (!list?.canEditItems) return;
		editing = item.id;
		editText = item.text;
		editAssignee = item.assigneeId ?? '';
		editDue = item.dueDate ?? '';
	}

	function saveEdit(event: SubmitEvent, item: ListItem) {
		event.preventDefault();
		const text = editText.trim();
		if (!text) return remove(item);
		const change: { text?: string; assigneeId?: string | null; dueDate?: string | null } = {};
		if (text !== item.text) change.text = text;
		if (isTodo && (editAssignee || null) !== item.assigneeId) change.assigneeId = editAssignee || null;
		if (isTodo && (editDue || null) !== item.dueDate) change.dueDate = editDue || null;
		if (Object.keys(change).length > 0) listSync.mutate({ type: 'updateItem', targetId: item.id, ...change });
		editing = null;
	}

	function remove(item: ListItem) {
		listSync.mutate({ type: 'deleteItem', targetId: item.id });
		editing = null;
	}

	function clearTicked() {
		listSync.mutate(...ticked.map((i) => ({ type: 'deleteItem' as const, targetId: i.id })));
	}

	function formatDue(date: string): string {
		return new Intl.DateTimeFormat(i18n.locale, { day: 'numeric', month: 'short' }).format(new Date(`${date}T00:00`));
	}

	// --- Reordering: drag the handle, or use the arrow keys on it -----------------------------

	let listEl = $state<HTMLUListElement>();
	let drag = $state<{ id: string; from: number; to: number; startY: number; dy: number; rects: DOMRect[] } | null>(null);

	function moveTo(item: ListItem, to: number) {
		const others = open.filter((i) => i.id !== item.id);
		const before = others[to - 1]?.position ?? null;
		const after = others[to]?.position ?? null;
		listSync.mutate({ type: 'updateItem', targetId: item.id, position: positionBetween(before, after) });
	}

	function dragStart(event: PointerEvent, index: number) {
		if (!listEl) return;
		event.preventDefault();
		(event.currentTarget as HTMLElement).setPointerCapture(event.pointerId);
		const rects = [...listEl.children].map((el) => el.getBoundingClientRect());
		drag = { id: open[index].id, from: index, to: index, startY: event.clientY, dy: 0, rects };
	}

	function dragMove(event: PointerEvent) {
		if (!drag) return;
		const dy = event.clientY - drag.startY;
		const r = drag.rects[drag.from];
		const center = r.top + r.height / 2 + dy;
		const to = drag.rects.filter((rect, i) => i !== drag!.from && rect.top + rect.height / 2 < center).length;
		drag = { ...drag, dy, to };
	}

	function dragEnd() {
		if (!drag) return;
		const item = open.find((i) => i.id === drag!.id); // a sync may have reordered the list meanwhile
		if (item && drag.to !== drag.from) moveTo(item, drag.to);
		drag = null;
	}

	function shiftOf(index: number): number {
		if (!drag || index === drag.from) return drag && index === drag.from ? drag.dy : 0;
		const h = drag.rects[drag.from].height;
		if (drag.to >= drag.from && index > drag.from && index <= drag.to) return -h;
		if (drag.to < drag.from && index >= drag.to && index < drag.from) return h;
		return 0;
	}

	function keyMove(event: KeyboardEvent, index: number) {
		const delta = event.key === 'ArrowUp' ? -1 : event.key === 'ArrowDown' ? 1 : 0;
		const to = index + delta;
		if (!delta || to < 0 || to >= open.length) return;
		event.preventDefault();
		moveTo(open[index], to);
	}

	// --- List settings -------------------------------------------------------------------------

	let menu = $state<'closed' | 'menu' | 'rename' | 'share'>('closed');
	let newTitle = $state('');
	let audience = $state<Principal[]>([]);

	function openRename() {
		newTitle = list?.title ?? '';
		menu = 'rename';
	}

	function openShare() {
		audience = [...(list?.audience ?? [])];
		menu = 'share';
	}

	function saveTitle(event: SubmitEvent) {
		event.preventDefault();
		if (newTitle.trim()) listSync.mutate({ type: 'updateList', targetId: id, title: newTitle.trim() });
		menu = 'closed';
	}

	function saveAudience(event: SubmitEvent) {
		event.preventDefault();
		listSync.mutate({ type: 'updateList', targetId: id, audience });
		menu = 'closed';
	}

	async function deleteList() {
		if (!list || !confirm(t('lists.confirmDelete', { title: list.title }))) return;
		await listSync.mutate({ type: 'deleteList', targetId: id });
		await goto('/lists', { replaceState: true });
	}
</script>

<a class="back" href="/lists">‹ {t('lists.title')}</a>

{#if list}
	<div class="title-row">
		<h1 class="page-title">{list.title}</h1>
		{#if list.canManage}
			<button class="more" aria-label={t('lists.menu')} aria-expanded={menu !== 'closed'} onclick={() => (menu = menu === 'closed' ? 'menu' : 'closed')}>⋯</button>
		{/if}
	</div>
	<SyncStatus />

	{#if menu === 'menu'}
		<div class="card menu">
			<button onclick={openRename}>{t('lists.rename')}</button>
			<button onclick={openShare}>{t('lists.share')}</button>
			<button class="danger" onclick={deleteList}>{t('lists.delete')}</button>
		</div>
	{:else if menu === 'rename'}
		<form class="card form" onsubmit={saveTitle}>
			<label class="field">
				{t('lists.name')}
				<input bind:value={newTitle} maxlength="80" required />
			</label>
			<div class="actions">
				<button class="button" type="submit">{t('common.save')}</button>
				<button class="button secondary" type="button" onclick={() => (menu = 'closed')}>{t('common.cancel')}</button>
			</div>
		</form>
	{:else if menu === 'share'}
		<form class="card form" onsubmit={saveAudience}>
			<div class="field">
				{t('lists.sharedWith')}
				<AudiencePicker bind:value={audience} />
			</div>
			<div class="actions">
				<button class="button" type="submit">{t('common.save')}</button>
				<button class="button secondary" type="button" onclick={() => (menu = 'closed')}>{t('common.cancel')}</button>
			</div>
		</form>
	{/if}

	{#if isGift}
		<p class="hint">
			{list.recipientId === me
				? t('lists.ownWishList')
				: t('lists.recipientNotice', { name: people.nameOf(list.recipientId) })}
		</p>
	{/if}

	{#snippet itemRow(item: ListItem, index: number, draggable: boolean)}
		{#if editing === item.id}
			<form class="edit" onsubmit={(e) => saveEdit(e, item)}>
				<input class="edit-text" bind:value={editText} maxlength="500" aria-label={t('lists.edit')} />
				{#if isTodo}
					<div class="edit-row">
						<label class="field">
							{t('lists.assignee')}
							<select bind:value={editAssignee}>
								<option value="">{t('lists.nobody')}</option>
								<option value={me}>{t('lists.me')}</option>
								{#each assignable as p (p.id)}<option value={p.id}>{p.displayName}</option>{/each}
							</select>
						</label>
						<label class="field">
							{t('lists.dueDate')}
							<input type="date" bind:value={editDue} min="1900-01-01" max="2200-12-31" />
						</label>
					</div>
				{/if}
				<div class="actions">
					<button class="button small" type="submit">{t('common.save')}</button>
					<button class="button secondary small" type="button" onclick={() => (editing = null)}>{t('common.cancel')}</button>
					<button class="button danger small" type="button" onclick={() => remove(item)}>{t('lists.deleteItem')}</button>
				</div>
			</form>
		{:else}
			<div class="item" class:checked={item.checked} class:archived={item.archived}>
				{#if draggable}
					<button
						class="handle"
						aria-label={t('lists.move', { text: item.text })}
						onpointerdown={(e) => dragStart(e, index)}
						onpointermove={dragMove}
						onpointerup={dragEnd}
						onpointercancel={() => (drag = null)}
						onkeydown={(e) => keyMove(e, index)}><Icon name="grip" size={20} /></button
					>
				{/if}
				{#if !isGift}
					<input
						class="check"
						type="checkbox"
						checked={item.checked}
						onchange={() => toggle(item)}
						aria-label={item.text}
					/>
				{/if}
				<button class="text" onclick={() => startEdit(item)} disabled={!list?.canEditItems || item.archived}>
					<span>{item.text}</span>
					{#if item.archived}<span class="meta">{t('lists.removedWish')}</span>{/if}
					{#if isTodo && (item.assigneeId || item.dueDate)}
						<span class="meta">
							{#if item.assigneeId}
								<Avatar id={item.assigneeId} name={people.nameOf(item.assigneeId) || '?'} size={20} />
								{people.nameOf(item.assigneeId)}
							{/if}
							{#if item.dueDate}
								<span class:overdue={!item.checked && item.dueDate < today}>
									{!item.checked && item.dueDate < today ? t('lists.overdue') : t('lists.due', { date: formatDue(item.dueDate) })}
								</span>
							{/if}
						</span>
					{/if}
				</button>
				<a class="details" href="/lists/{list?.id}/items/{item.id}" aria-label={t('lists.details', { text: item.text })}>
					{#if commentCounts.get(item.id)}
						<span title={tp('lists.commentCount', commentCounts.get(item.id)!)}><Icon name="comment" size={16} />{commentCounts.get(item.id)}</span>
					{/if}
					{#if photoCounts.get(item.id)}
						<span title={tp('lists.photoCount', photoCounts.get(item.id)!)}><Icon name="camera" size={16} />{photoCounts.get(item.id)}</span>
					{/if}
					<Icon name="chevron" size={18} />
				</a>
				{#if isGift && list?.canReserve}
					{@const by = reservedBy.get(item.id)}
					{#if by === me}
						<span class="reserved mine">{t('lists.reservedByYou')}</span>
						<button class="button secondary small" onclick={() => listSync.mutate({ type: 'unreserveItem', targetId: item.id })}>
							{t('lists.cancelReservation')}
						</button>
					{:else if by}
						<span class="reserved">{t('lists.reservedBy', { name: people.nameOf(by) })}</span>
					{:else if !item.archived}
						<button class="button small" onclick={() => listSync.mutate({ type: 'reserveItem', targetId: item.id })}>
							{t('lists.reserve')}
						</button>
					{/if}
				{/if}
			</div>
		{/if}
	{/snippet}

	{#if open.length > 0}
		<ul class="card list" bind:this={listEl}>
			{#each open as item, index (item.id)}
				<li
					class:dragging={drag?.id === item.id}
					style:transform={drag ? `translateY(${shiftOf(index)}px)` : undefined}
				>
					{@render itemRow(item, index, list.canEditItems && open.length > 1)}
				</li>
			{/each}
		</ul>
	{/if}

	{#if list.canEditItems}
		<form class="add" onsubmit={add}>
			<input
				bind:value={newText}
				placeholder={isGift ? t('lists.addWish') : t('lists.addItem')}
				aria-label={isGift ? t('lists.addWish') : t('lists.addItem')}
				maxlength="500"
				enterkeyhint="enter"
			/>
			<button class="button" type="submit" disabled={!newText.trim()}>{t('lists.add')}</button>
		</form>
	{/if}

	{#if ticked.length > 0}
		<ul class="card list done">
			{#each ticked as item, index (item.id)}
				<li>{@render itemRow(item, index, false)}</li>
			{/each}
		</ul>
		<div class="actions center">
			<button class="button secondary small" onclick={clearTicked}>{tp('lists.clearChecked', ticked.length)}</button>
		</div>
	{/if}

	{#if archived.length > 0}
		<ul class="card list done">
			{#each archived as item, index (item.id)}
				<li>{@render itemRow(item, index, false)}</li>
			{/each}
		</ul>
	{/if}
{:else if listSync.settled}
	<p class="error">{t('error.not_found')}</p>
{/if}

<style>
	.title-row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
	}

	.more {
		width: 40px;
		height: 40px;
		border: 0;
		border-radius: 50%;
		background: transparent;
		color: var(--text-muted);
		font-size: 22px;
	}

	.menu {
		display: grid;
	}

	.menu button {
		min-height: 48px;
		padding: 0 var(--space);
		border: 0;
		background: transparent;
		color: var(--text);
		text-align: left;
	}

	.menu button + button {
		border-top: 1px solid var(--border);
	}

	.menu .danger {
		color: var(--accent);
	}

	li {
		background: var(--surface);
		transition: transform 120ms ease;
	}

	li.dragging {
		position: relative;
		z-index: 1;
		transition: none;
		box-shadow: 0 6px 20px rgb(0 0 0 / 18%);
	}

	.item {
		display: flex;
		align-items: center;
		gap: 6px;
		min-height: 52px;
		padding: 4px var(--space) 4px 4px;
	}

	/* Beside a reservation, a wish keeps a readable width on small phones. */
	.item:has(.reserved, > .button) {
		flex-wrap: wrap;
		justify-content: flex-end;
	}

	.item:has(.reserved, > .button) .text {
		flex-basis: 55%;
	}

	.handle {
		display: grid;
		place-items: center;
		width: 36px;
		height: 44px;
		border: 0;
		background: transparent;
		color: var(--text-muted);
		touch-action: none;
		cursor: grab;
	}

	.check {
		flex: none;
		width: 22px;
		height: 22px;
		margin: 0 6px 0 8px;
		accent-color: var(--accent);
	}

	.text {
		flex: 1;
		min-width: 0;
		display: grid;
		gap: 2px;
		padding: 8px 4px;
		border: 0;
		background: transparent;
		color: var(--text);
		text-align: left;
		overflow-wrap: anywhere;
	}

	.text:disabled {
		cursor: default;
	}

	.checked .text > span:first-child,
	.archived .text > span:first-child {
		color: var(--text-muted);
		text-decoration: line-through;
	}

	.meta {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 2px 6px;
		color: var(--text-muted);
		font-size: 13px;
	}

	.overdue {
		color: var(--accent);
		font-weight: 600;
	}

	.details {
		display: flex;
		align-items: center;
		gap: 6px;
		flex: none;
		min-width: 36px;
		min-height: 44px;
		justify-content: flex-end;
		color: var(--text-muted);
		font-size: 13px;
		text-decoration: none;
	}

	.details span {
		display: inline-flex;
		align-items: center;
		gap: 2px;
	}

	.reserved {
		color: var(--text-muted);
		font-size: 13px;
		overflow-wrap: anywhere;
	}

	.reserved.mine {
		color: var(--calendar);
		font-weight: 600;
	}

	.edit {
		display: grid;
		gap: 10px;
		padding: 12px var(--space);
	}

	.edit-text,
	.add input {
		font: inherit;
		min-height: 44px;
		padding: 0 12px;
		border-radius: var(--radius-small);
		border: 1px solid var(--border);
		background: var(--bg);
		color: var(--text);
	}

	.edit-row {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 10px;
	}

	.add {
		display: flex;
		gap: 8px;
	}

	.add input {
		flex: 1;
		min-width: 0;
	}

	.done {
		opacity: 0.85;
	}

	.center {
		justify-content: center;
	}
</style>
