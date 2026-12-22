<script lang="ts">
	import { goto } from '$app/navigation';
	import { api, type Person } from '#lib/api/client.js';
	import { messageFor } from '#lib/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import PersonRow from '#lib/components/PersonRow.svelte';

	let name = $state('');
	let people = $state<Person[]>([]);
	let selected = $state<string[]>([]);
	let error = $state('');

	$effect(() => {
		api
			.listPeople()
			.then((list) => (people = list))
			.catch((e) => (error = messageFor(e)));
	});

	function toggle(id: string) {
		selected = selected.includes(id) ? selected.filter((s) => s !== id) : [...selected, id];
	}

	let busy = $state(false);
	async function create(event: SubmitEvent) {
		event.preventDefault();
		if (busy) return;
		busy = true;
		error = '';
		try {
			const g = await api.createGroup(name, selected);
			await goto(`/members/groups/${g.id}`, { replaceState: true });
		} catch (e) {
			error = messageFor(e);
		} finally {
			busy = false;
		}
	}
</script>

<a class="back" href="/members">‹ {t('members.title')}</a>
<h1 class="page-title">{t('members.newGroup')}</h1>

<form class="section" onsubmit={create}>
	<div class="card form">
		<label class="field">
			{t('group.name')}
			<input bind:value={name} placeholder={t('group.namePlaceholder')} maxlength="60" required />
		</label>
	</div>

	<h2 class="section-title">{t('group.pickMembers')}</h2>
	{#if people.length > 0}
		<ul class="card list">
			{#each people as p (p.id)}
				<li>
					<label class="pick">
						<PersonRow id={p.id} name={p.displayName} subtitle={p.kind === 'managed' ? t('kind.managed') : ''}>
							{#snippet trailing()}
								<input type="checkbox" checked={selected.includes(p.id)} onchange={() => toggle(p.id)} />
							{/snippet}
						</PersonRow>
					</label>
				</li>
			{/each}
		</ul>
	{:else}
		<p class="hint">{t('members.emptyPeople')}</p>
	{/if}

	{#if error}<p class="error" role="alert">{error}</p>{/if}
	<div class="actions"><button class="button" type="submit" disabled={busy}>{t('group.create')}</button></div>
</form>

<style>
	.pick {
		display: block;
		cursor: pointer;
	}

	input[type='checkbox'] {
		width: 22px;
		height: 22px;
		accent-color: var(--accent);
	}
</style>
