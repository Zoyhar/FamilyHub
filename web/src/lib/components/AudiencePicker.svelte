<script lang="ts">
	import { onMount } from 'svelte';
	import { api, type GroupSummary, type HouseholdSummary, type Person, type Principal } from '#lib/api/client.js';
	import { t } from '#lib/i18n/index.svelte.js';

	/** Who can see something: households, groups and individual people the user knows. */
	let { value = $bindable([]) }: { value: Principal[] } = $props();

	let households = $state<HouseholdSummary[]>([]);
	let groups = $state<GroupSummary[]>([]);
	let people = $state<Person[]>([]);

	onMount(async () => {
		[households, groups, people] = await Promise.all([
			api.listHouseholds().catch(() => []),
			api.listGroups().catch(() => []),
			api.listPeople().catch(() => [])
		]);
	});

	const has = (type: Principal['type'], id: string) => value.some((p) => p.type === type && p.id === id);

	function toggle(type: Principal['type'], id: string) {
		value = has(type, id) ? value.filter((p) => !(p.type === type && p.id === id)) : [...value, { type, id }];
	}

	const sections = $derived([
		{ type: 'household' as const, title: t('members.households'), items: households.map((h) => ({ id: h.id, name: h.name })) },
		{ type: 'group' as const, title: t('members.groups'), items: groups.map((g) => ({ id: g.id, name: g.name })) },
		{
			type: 'user' as const,
			title: t('members.people'),
			items: people.filter((p) => p.kind === 'full').map((p) => ({ id: p.id, name: p.displayName }))
		}
	]);
</script>

<div class="picker">
	{#if value.length === 0}<p class="nobody">{t('audience.nobody')}</p>{/if}
	{#each sections as section (section.type)}
		{#if section.items.length > 0}
			<fieldset>
				<legend>{section.title}</legend>
				{#each section.items as item (item.id)}
					<label class="chip" class:on={has(section.type, item.id)}>
						<input
							type="checkbox"
							checked={has(section.type, item.id)}
							onchange={() => toggle(section.type, item.id)}
						/>
						{item.name}
					</label>
				{/each}
			</fieldset>
		{/if}
	{/each}
</div>

<style>
	.picker {
		display: grid;
		gap: 10px;
	}

	fieldset {
		min-width: 0;
		border: 0;
		margin: 0;
		padding: 0;
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}

	legend {
		width: 100%;
		margin-bottom: 6px;
		color: var(--text-muted);
		font-size: 12px;
		font-weight: 600;
		text-transform: uppercase;
		letter-spacing: 0.04em;
	}

	.chip {
		min-width: 0;
		overflow-wrap: anywhere;
		display: inline-flex;
		align-items: center;
		min-height: 34px;
		padding: 0 12px;
		border-radius: 999px;
		border: 1px solid var(--border);
		background: var(--surface);
		font-size: 14px;
		cursor: pointer;
	}

	.chip.on {
		border-color: var(--accent);
		background: var(--accent-soft);
		color: var(--accent);
		font-weight: 600;
	}

	.chip input {
		position: absolute;
		opacity: 0;
		pointer-events: none;
	}

	.chip:has(input:focus-visible) {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}

	.nobody {
		margin: 0;
		color: var(--text-muted);
		font-size: 14px;
	}
</style>
