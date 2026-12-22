<script lang="ts">
	import { page } from '$app/state';
	import { api, type HouseholdSummary, type Person, type Principal, type RelationType } from '#lib/api/client.js';
	import { age, formatBirthdate } from '#lib/birthdays.js';
	import { today } from '#lib/calendar/time.js';
	import { messageFor } from '#lib/errors.js';
	import { i18n, t, tp } from '#lib/i18n/index.svelte.js';
	import AudiencePicker from '#lib/components/AudiencePicker.svelte';
	import Avatar from '#lib/components/Avatar.svelte';
	import PersonRow from '#lib/components/PersonRow.svelte';
	import ShareMessage from '#lib/components/ShareMessage.svelte';

	const RELATIONS: RelationType[] = ['partner', 'parent', 'child', 'sibling', 'grandparent', 'grandchild', 'family', 'friend'];

	const id = $derived(page.params.id ?? '');
	let person = $state<Person | null>(null);
	let error = $state('');
	let actionError = $state('');
	let notice = $state('');

	let editing = $state(false);
	let editName = $state('');
	let editBirthdate = $state('');
	let editAudience = $state<Principal[]>([]);

	let myHouseholds = $state<HouseholdSummary[]>([]);
	let adults = $state<Person[]>([]);
	let handoverEmail = $state('');
	let handedOverTo = $state('');

	async function load() {
		try {
			person = await api.getPerson(id);
			error = '';
			if (person.canEdit) {
				[myHouseholds, adults] = await Promise.all([api.listHouseholds(), api.listPeople()]);
			}
		} catch (e) {
			error = messageFor(e);
		}
	}

	$effect(() => {
		if (id) load();
	});

	async function run(action: () => Promise<unknown>) {
		actionError = '';
		notice = '';
		try {
			await action();
			await load();
			return true;
		} catch (e) {
			actionError = messageFor(e);
			return false;
		}
	}

	function setRelation(value: string) {
		run(() => (value ? api.setRelation(id, value as RelationType) : api.clearRelation(id)));
	}

	function startEditing() {
		if (!person) return;
		editName = person.displayName;
		editBirthdate = person.birthdate ?? '';
		editAudience = [...person.birthdateAudience];
		editing = true;
	}

	async function save(event: SubmitEvent) {
		event.preventDefault();
		const ok = await run(() =>
			api.updatePerson(id, {
				displayName: editName,
				birthdate: editBirthdate || null,
				birthdateAudience: editAudience
			})
		);
		if (ok) editing = false;
	}

	// One looks after a child for as long as one shares a household with them.
	const guardianCandidates = $derived(
		adults.filter(
			(p) =>
				p.kind === 'full' &&
				!person?.guardians.some((g) => g.id === p.id) &&
				p.households.some((h) => person?.households.some((c) => c.id === h.id))
		)
	);
	const otherHouseholds = $derived(
		myHouseholds.filter((h) => h.myRole === 'admin' && !person?.households.some((s) => s.id === h.id))
	);
	// A handover is an invitation, so it goes through a shared household the user administers.
	const handoverHousehold = $derived(
		myHouseholds.find((h) => h.myRole === 'admin' && person?.households.some((s) => s.id === h.id))
	);

	async function handover(event: SubmitEvent) {
		event.preventDefault();
		if (!handoverHousehold || !person) return;
		const email = handoverEmail.trim();
		if (await run(() => api.invite(handoverHousehold.id, email, 'member', id))) {
			handoverEmail = '';
			handedOverTo = email;
		}
	}
</script>

<a class="back" href="/members">‹ {t('members.title')}</a>
{#if error}<p class="error">{error}</p>{/if}

{#if person}
	<header class="hero">
		<Avatar id={person.id} name={person.displayName} size={72} />
		<h1 class="page-title">{person.displayName}</h1>
		{#if person.kind === 'managed'}<span class="badge">{t('kind.managed')}</span>{/if}
		{#if person.email}<p class="hint">{person.email}</p>{/if}
	</header>

	{#if actionError}<p class="error" role="alert">{actionError}</p>{/if}
	{#if notice}<p class="hint" role="status">{notice}</p>{/if}

	<section class="card facts">
		<div class="fact">
			<span class="label">{t('person.birthday')}</span>
			<span>
				{#if person.birthdate}
					{formatBirthdate(person.birthdate, i18n.locale)} · {tp('person.age', age(person.birthdate) ?? 0)}
				{:else}
					<span class="hint">{t('person.hidden')}</span>
				{/if}
			</span>
		</div>
		<label class="fact">
			<span class="label">{t('person.relation')}</span>
			<select value={person.relation ?? ''} onchange={(e) => setRelation(e.currentTarget.value)}>
				<option value="">{t('person.relationNone')}</option>
				{#each RELATIONS as r (r)}<option value={r}>{t(`relation.${r}`)}</option>{/each}
			</select>
		</label>
	</section>

	{#if person.households.length > 0 || person.groups.length > 0}
		<section class="section">
			<div class="chips">
				{#each person.households as h (h.id)}<a class="badge" href="/members/households/{h.id}">{h.name}</a>{/each}
				{#each person.groups as g (g.id)}<a class="badge" href="/members/groups/{g.id}">{g.name}</a>{/each}
			</div>
		</section>
	{/if}

	{#if person.kind === 'managed'}
		<section class="section">
			<h2 class="section-title">{t('person.guardians')}</h2>
			<ul class="card list">
				{#each person.guardians as g (g.id)}
					<li><PersonRow id={g.id} name={g.displayName} href="/members/people/{g.id}" /></li>
				{/each}
			</ul>
			{#if person.canEdit && guardianCandidates.length > 0}
				<label class="field">
					{t('person.addGuardian')}
					<select onchange={(e) => e.currentTarget.value && run(() => api.addGuardian(id, e.currentTarget.value))}>
						<option value="">—</option>
						{#each guardianCandidates as p (p.id)}<option value={p.id}>{p.displayName}</option>{/each}
					</select>
				</label>
			{/if}
		</section>
	{/if}

	{#if person.canEdit && otherHouseholds.length > 0}
		<section class="section">
			<label class="field">
				{t('person.addHousehold')}
				<select onchange={(e) => e.currentTarget.value && run(() => api.addChildToHousehold(e.currentTarget.value, id))}>
					<option value="">—</option>
					{#each otherHouseholds as h (h.id)}<option value={h.id}>{h.name}</option>{/each}
				</select>
			</label>
			<p class="hint">{t('person.addHouseholdHint', { name: person.displayName })}</p>
		</section>
	{/if}

	{#if person.canEdit}
		<section class="section">
			{#if !editing}
				<div class="actions"><button class="button secondary" onclick={startEditing}>{t('person.edit')}</button></div>
			{:else}
				<form class="card form" onsubmit={save}>
					<label class="field">
						{t('profile.displayName')}
						<input bind:value={editName} maxlength="80" required />
					</label>
					<label class="field">
						{t('profile.birthdate')}
						<input type="date" bind:value={editBirthdate} min="1900-01-01" max={today()} />
					</label>
					<div class="field">
						{t('profile.birthdateVisibility')}
						<AudiencePicker bind:value={editAudience} />
					</div>
					<div class="actions">
						<button class="button" type="submit">{t('common.save')}</button>
						<button class="button secondary" type="button" onclick={() => (editing = false)}>{t('common.cancel')}</button>
					</div>
				</form>
			{/if}
		</section>

		{#if handoverHousehold}
			<section class="section">
				<h2 class="section-title">{t('person.handover', { name: person.displayName })}</h2>
				<form class="card form" onsubmit={handover}>
					<p class="hint">{t('person.handoverHint', { name: person.displayName })}</p>
					<label class="field">
						{t('household.inviteEmail')}
						<input type="email" bind:value={handoverEmail} autocomplete="off" required />
					</label>
					<div class="actions"><button class="button" type="submit">{t('person.handoverSend')}</button></div>
					{#if handedOverTo}
						<ShareMessage
							intro={t('household.inviteCreated', { email: handedOverTo })}
							message={t('person.handoverMessage', { name: person.displayName, url: location.origin })}
						/>
					{/if}
				</form>
			</section>
		{/if}
	{/if}
{/if}

<style>
	.hero {
		display: grid;
		justify-items: center;
		gap: 6px;
		padding: 8px 0;
		text-align: center;
	}

	.facts {
		display: grid;
	}

	.fact {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
		min-height: 56px;
		padding: 8px var(--space);
	}

	.fact + .fact {
		border-top: 1px solid var(--border);
	}

	.label {
		color: var(--text-muted);
		font-size: 14px;
	}

	.fact select {
		font: inherit;
		min-height: 40px;
		padding: 0 8px;
		border-radius: var(--radius-small);
		border: 1px solid var(--border);
		background: var(--bg);
		color: var(--text);
	}

	.chips {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}

	.chips .badge {
		white-space: normal;
		overflow-wrap: anywhere;
		text-decoration: none;
		font-size: 13px;
		padding: 4px 10px;
	}
</style>
