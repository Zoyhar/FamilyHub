<script lang="ts">
	import { page } from '$app/state';
	import { api, type Principal } from '#lib/api/client.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { PALETTE } from '#lib/calendar/format.js';
	import { listSync } from '#lib/lists/sync.svelte.js';
	import { people } from '#lib/people.svelte.js';
	import AudiencePicker from '#lib/components/AudiencePicker.svelte';
	import SyncStatus from '#lib/lists/SyncStatus.svelte';

	$effect(() => {
		people.load();
	});

	const calendars = $derived([...listSync.calendar.calendars.values()].sort((a, b) => a.name.localeCompare(b.name)));

	// null: no form; '': a new calendar; otherwise the calendar being edited.
	let editing = $state<string | null>(null);
	let name = $state('');
	let color = $state(PALETTE[4]);
	let audience = $state<Principal[]>([]);
	let loadingDefaults = $state(false);

	async function startNew() {
		editing = '';
		name = '';
		color = PALETTE[calendars.length % PALETTE.length];
		audience = [];
		// Like lists, a new calendar is shared with all the user's households by default. Saving waits for
		// them, or a quick tap would create a personal calendar by accident.
		loadingDefaults = true;
		try {
			audience = (await api.listHouseholds()).map((h) => ({ type: 'household' as const, id: h.id }));
		} catch {
			// Offline: the user picks the audience by hand.
		} finally {
			loadingDefaults = false;
		}
	}

	if (page.url.searchParams.get('new')) void startNew();

	function startEdit(id: string) {
		const c = listSync.calendar.calendars.get(id);
		if (!c?.canManage) return;
		editing = id;
		name = c.name;
		color = c.color;
		audience = [...c.audience];
	}

	async function save(event: SubmitEvent) {
		event.preventDefault();
		const fields = { title: name.trim(), color, audience: $state.snapshot(audience) };
		if (editing === '') await listSync.mutate({ type: 'createCalendar', targetId: crypto.randomUUID(), ...fields });
		else if (editing) await listSync.mutate({ type: 'updateCalendar', targetId: editing, ...fields });
		editing = null;
	}

	async function remove() {
		const c = editing ? listSync.calendar.calendars.get(editing) : undefined;
		if (!c || !confirm(t('calendar.confirmDeleteCalendar', { name: c.name }))) return;
		await listSync.mutate({ type: 'deleteCalendar', targetId: c.id });
		editing = null;
	}
</script>

<a class="back" href="/calendar">‹ {t('nav.calendar')}</a>
<div class="title-row">
	<h1 class="page-title">{t('calendar.calendars')}</h1>
	{#if editing === null}<button class="button small" onclick={startNew}>+ {t('calendar.newCalendar')}</button>{/if}
</div>
<SyncStatus />

{#if editing !== null}
	<form class="card form" onsubmit={save}>
		<label class="field">
			{t('calendar.name')}
			<input bind:value={name} placeholder={t('calendar.namePlaceholder')} maxlength="60" required />
		</label>
		<div class="field">
			{t('calendar.color')}
			<div class="palette" role="radiogroup" aria-label={t('calendar.color')}>
				{#each PALETTE as c (c)}
					<label class="swatch" style:--swatch={c}>
						<input type="radio" name="color" value={c} bind:group={color} aria-label={c} />
					</label>
				{/each}
			</div>
		</div>
		<div class="field">
			{t('calendar.sharedWith')}
			<AudiencePicker bind:value={audience} />
		</div>
		<div class="actions">
			<button class="button" type="submit" disabled={!name.trim() || loadingDefaults}>{editing === '' ? t('calendar.create') : t('common.save')}</button>
			<button class="button secondary" type="button" onclick={() => (editing = null)}>{t('common.cancel')}</button>
			{#if editing}<button class="button danger" type="button" onclick={remove}>{t('calendar.deleteCalendar')}</button>{/if}
		</div>
	</form>
{/if}

{#if calendars.length > 0}
	<ul class="card list">
		{#each calendars as c (c.id)}
			<li>
				<button class="row" onclick={() => startEdit(c.id)} disabled={!c.canManage} style:--cal-color={c.color}>
					<span class="dot"></span>
					<span class="text">
						<strong>{c.name}</strong>
						{#if !c.canManage}
							<span>{c.canAddEvents ? t('calendar.ownedBy', { name: people.nameOf(c.ownerId) || '?' }) : t('calendar.sharedEvents')}</span>
						{/if}
					</span>
				</button>
			</li>
		{/each}
	</ul>
{:else if listSync.ready && editing === null}
	<p class="hint">{t('calendar.noCalendars')}</p>
{/if}

<style>
	.title-row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
	}

	.palette {
		display: flex;
		gap: 10px;
		flex-wrap: wrap;
	}

	.swatch {
		width: 36px;
		height: 36px;
		border-radius: 50%;
		background: var(--swatch);
		cursor: pointer;
	}

	.swatch:has(input:checked) {
		box-shadow:
			0 0 0 3px var(--surface),
			0 0 0 5px var(--swatch);
	}

	.swatch:has(input:focus-visible) {
		outline: 2px solid var(--accent);
		outline-offset: 4px;
	}

	.swatch input {
		opacity: 0;
		width: 100%;
		height: 100%;
		margin: 0;
	}

	.row {
		display: flex;
		align-items: center;
		gap: 12px;
		width: 100%;
		min-height: 56px;
		padding: 10px var(--space);
		border: 0;
		background: transparent;
		color: var(--text-muted);
		font: inherit;
		text-align: left;
	}

	.row:disabled {
		cursor: default;
	}

	.dot {
		flex: none;
		width: 14px;
		height: 14px;
		border-radius: 50%;
		background: var(--cal-color);
	}

	.text {
		display: grid;
		font-size: 13px;
	}

	.text strong {
		color: var(--text);
		font-size: 16px;
	}
</style>
