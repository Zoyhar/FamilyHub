<script lang="ts">
	import { goto } from '$app/navigation';
	import { api, type GroupSummary, type HouseholdSummary, type Person } from '#lib/api/client.js';
	import { formatDayMonth, nextBirthday } from '#lib/birthdays.js';
	import { messageFor } from '#lib/errors.js';
	import { i18n, t, tp } from '#lib/i18n/index.svelte.js';
	import { session } from '#lib/session.svelte.js';
	import Icon from '#lib/components/Icon.svelte';
	import PersonRow from '#lib/components/PersonRow.svelte';

	let households = $state<HouseholdSummary[]>([]);
	let groups = $state<GroupSummary[]>([]);
	let people = $state<Person[]>([]);
	let loaded = $state(false);
	let error = $state('');

	let creating = $state(false);
	let newName = $state('');
	let createError = $state('');

	async function load() {
		try {
			[households, groups, people] = await Promise.all([api.listHouseholds(), api.listGroups(), api.listPeople()]);
			error = '';
		} catch (e) {
			error = messageFor(e);
		}
		loaded = true;
	}

	$effect(() => {
		load();
	});

	let busy = $state(false);
	async function createHousehold(event: SubmitEvent) {
		event.preventDefault();
		if (busy) return;
		busy = true;
		createError = '';
		try {
			const hh = await api.createHousehold(newName);
			await goto(`/members/households/${hh.id}`);
		} catch (e) {
			createError = messageFor(e);
		} finally {
			busy = false;
		}
	}

	const birthdays = $derived.by(() => {
		const all = [
			...people.map((p) => ({ id: p.id, name: p.displayName, birthdate: p.birthdate })),
			...(session.me ? [{ id: session.me.id, name: t('common.you'), birthdate: session.me.birthdate }] : [])
		];
		return all
			.flatMap((p) => {
				const next = p.birthdate ? nextBirthday(p.birthdate) : null;
				return next && next.inDays <= 60 ? [{ ...p, next }] : [];
			})
			.sort((a, b) => a.next.inDays - b.next.inDays)
			.slice(0, 5);
	});

	function subtitle(p: Person): string {
		if (p.relation) return t(`relation.${p.relation}`);
		if (p.kind === 'managed') return t('kind.managed');
		return [...p.households, ...p.groups].map((r) => r.name).join(' · ');
	}
</script>

<h1 class="page-title">{t('members.title')}</h1>
{#if error}<p class="error">{error}</p>{/if}

{#if birthdays.length > 0}
	<section class="section">
		<h2 class="section-title">{t('members.upcomingBirthdays')}</h2>
		<ul class="card list">
			{#each birthdays as b (b.id)}
				<li>
					<PersonRow
						id={b.id}
						name={b.name}
						subtitle="{formatDayMonth(b.next.date, i18n.locale)} · {tp('person.age', b.next.turns)}"
						href={b.id === session.me?.id ? '/settings' : `/members/people/${b.id}`}
					>
						{#snippet trailing()}
							<span class="badge" class:accent={b.next.inDays <= 7}>
								{b.next.inDays === 0 ? t('members.birthdayToday') : tp('members.birthdayIn', b.next.inDays)}
							</span>
						{/snippet}
					</PersonRow>
				</li>
			{/each}
		</ul>
	</section>
{/if}

<section class="section">
	<h2 class="section-title">
		{t('members.households')}
		<button class="link" onclick={() => (creating = !creating)}>+ {t('members.newHousehold')}</button>
	</h2>
	{#if creating}
		<form class="card form" onsubmit={createHousehold}>
			<label class="field">
				{t('members.newHousehold')}
				<input bind:value={newName} placeholder={t('household.namePlaceholder')} maxlength="60" required />
			</label>
			{#if createError}<p class="error">{createError}</p>{/if}
			<div class="actions">
				<button class="button" type="submit">{t('common.create')}</button>
				<button class="button secondary" type="button" onclick={() => (creating = false)}>{t('common.cancel')}</button>
			</div>
		</form>
	{/if}
	{#if households.length > 0}
		<ul class="card list">
			{#each households as h (h.id)}
				<li>
					<a class="item" href="/members/households/{h.id}">
						<span class="text">
							<strong>{h.name}</strong>
							<span>{tp('members.memberCount', h.memberCount)}</span>
						</span>
						{#if h.myRole === 'admin'}<span class="badge">{t('role.admin')}</span>{/if}
						<Icon name="chevron" size={18} />
					</a>
				</li>
			{/each}
		</ul>
	{:else if loaded && !creating}
		<p class="hint">{t('members.emptyHouseholds')}</p>
	{/if}
</section>

<section class="section">
	<h2 class="section-title">
		{t('members.groups')}
		<a class="link" href="/members/groups/new">+ {t('members.newGroup')}</a>
	</h2>
	{#if groups.length > 0}
		<ul class="card list">
			{#each groups as g (g.id)}
				<li>
					<a class="item" href="/members/groups/{g.id}">
						<span class="text">
							<strong>{g.name}</strong>
							<span>{tp('members.memberCount', g.memberCount)}</span>
						</span>
						<Icon name="chevron" size={18} />
					</a>
				</li>
			{/each}
		</ul>
	{:else if loaded}
		<p class="hint">{t('members.emptyGroups')}</p>
	{/if}
</section>

<section class="section">
	<h2 class="section-title">{t('members.people')}</h2>
	{#if people.length > 0}
		<ul class="card list">
			{#each people as p (p.id)}
				<li><PersonRow id={p.id} name={p.displayName} subtitle={subtitle(p)} href="/members/people/{p.id}" /></li>
			{/each}
		</ul>
	{:else if loaded}
		<p class="hint">{t('members.emptyPeople')}</p>
	{/if}
</section>

<style>
	.item {
		display: flex;
		align-items: center;
		gap: 12px;
		padding: 12px var(--space);
		min-height: 60px;
		color: var(--text-muted);
		text-decoration: none;
	}

	.text {
		flex: 1;
		display: grid;
		font-size: 13px;
	}

	.text strong {
		color: var(--text);
		font-size: 16px;
		font-weight: 600;
	}
</style>
