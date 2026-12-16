<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, type Group, type Person } from '#lib/api/client.js';
	import { messageFor } from '#lib/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { session } from '#lib/session.svelte.js';
	import PersonRow from '#lib/components/PersonRow.svelte';

	const id = $derived(page.params.id ?? '');
	let group = $state<Group | null>(null);
	let people = $state<Person[]>([]);
	let error = $state('');
	let actionError = $state('');
	let adding = $state(false);
	let renaming = $state(false);
	let newName = $state('');

	const isAdmin = $derived(group?.myRole === 'admin');
	const candidates = $derived(people.filter((p) => !group?.members.some((m) => m.person.id === p.id)));

	async function load() {
		try {
			group = await api.getGroup(id);
			error = '';
		} catch (e) {
			error = messageFor(e);
		}
	}

	$effect(() => {
		if (id) load();
	});

	async function run(action: () => Promise<unknown>) {
		actionError = '';
		try {
			await action();
			await load();
			return true;
		} catch (e) {
			actionError = messageFor(e);
			return false;
		}
	}

	async function startAdding() {
		adding = true;
		people = await api.listPeople().catch(() => []);
	}

	async function rename(event: SubmitEvent) {
		event.preventDefault();
		if (await run(() => api.renameGroup(id, newName))) renaming = false;
	}

	async function leaveOrDelete(kind: 'leave' | 'delete') {
		if (!group || !session.me) return;
		if (kind === 'delete' && !confirm(t('group.confirmDelete', { group: group.name }))) return;
		actionError = '';
		try {
			if (kind === 'delete') await api.deleteGroup(id);
			else await api.removeGroupMember(id, session.me.id);
			await goto('/members');
		} catch (e) {
			actionError = messageFor(e);
		}
	}
</script>

<a class="back" href="/members">‹ {t('members.title')}</a>
{#if error}<p class="error">{error}</p>{/if}

{#if group}
	{#if renaming}
		<form class="card form" onsubmit={rename}>
			<label class="field">
				{t('group.name')}
				<input bind:value={newName} maxlength="60" required />
			</label>
			<div class="actions">
				<button class="button" type="submit">{t('common.save')}</button>
				<button class="button secondary" type="button" onclick={() => (renaming = false)}>{t('common.cancel')}</button>
			</div>
		</form>
	{:else}
		<div class="title-row">
			<h1 class="page-title">{group.name}</h1>
			{#if isAdmin}
				<button class="button secondary small" onclick={() => ((newName = group?.name ?? ''), (renaming = true))}>
					{t('household.rename')}
				</button>
			{/if}
		</div>
	{/if}

	{#if actionError}<p class="error" role="alert">{actionError}</p>{/if}

	<ul class="card list">
		{#each group.members as m (m.person.id)}
			<li>
				<PersonRow
					id={m.person.id}
					name={m.person.displayName}
						suffix={m.person.id === session.me?.id ? t('common.you') : ''}
					subtitle={m.person.kind === 'managed' ? t('kind.managed') : ''}
					href={m.person.id === session.me?.id ? '/settings' : `/members/people/${m.person.id}`}
				>
					{#snippet trailing()}
						{#if m.role === 'admin'}<span class="badge accent">{t('role.admin')}</span>{/if}
						{#if isAdmin && m.person.id !== session.me?.id}
							<button
								class="button danger small"
								onclick={() => run(() => api.removeGroupMember(id, m.person.id))}
								aria-label="{t('household.remove')}: {m.person.displayName}">✕</button
							>
						{/if}
					{/snippet}
				</PersonRow>
			</li>
		{/each}
	</ul>

	{#if isAdmin}
		<section class="section">
			<h2 class="section-title">
				{t('group.add')}
				{#if !adding}<button class="link" onclick={startAdding}>+</button>{/if}
			</h2>
			{#if adding}
				{#if candidates.length > 0}
					<ul class="card list">
						{#each candidates as p (p.id)}
							<li>
								<PersonRow id={p.id} name={p.displayName} subtitle={p.kind === 'managed' ? t('kind.managed') : ''}>
									{#snippet trailing()}
										<button class="button small" onclick={() => run(() => api.addGroupMember(id, p.id))}>+</button>
									{/snippet}
								</PersonRow>
							</li>
						{/each}
					</ul>
				{:else}
					<p class="hint">{t('group.everyoneAdded')}</p>
				{/if}
			{/if}
		</section>
	{/if}

	<div class="actions footer">
		<button class="button danger" onclick={() => leaveOrDelete('leave')}>{t('group.leave')}</button>
		{#if isAdmin}<button class="button danger" onclick={() => leaveOrDelete('delete')}>{t('group.delete')}</button>{/if}
	</div>
{/if}

<style>
	.title-row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
	}

	.footer {
		justify-content: center;
		padding: 8px 0;
	}
</style>
