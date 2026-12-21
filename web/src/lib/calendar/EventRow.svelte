<script lang="ts">
	import { people } from '#lib/people.svelte.js';
	import { session } from '#lib/session.svelte.js';
	import Avatar from '#lib/components/Avatar.svelte';
	import type { Occurrence } from './occurrences.js';
	import { birthdayPerson } from './birthdays.js';
	import { timeRange } from './format.js';

	let { o, color }: { o: Occurrence; color: string } = $props();

	const birthday = $derived(birthdayPerson(o.event));

	// A changed occurrence is a real event; other occurrences of a series open the series at that date.
	const href = $derived(
		birthday
			? birthday === session.me?.id
				? '/settings'
				: `/members/people/${birthday}`
			: `/calendar/event/${o.event.id}` + (o.recurrenceId && !o.event.recurrenceOf ? `?at=${encodeURIComponent(o.recurrenceId)}` : '')
	);
</script>

<a class="row" {href} style:--event-color={color}>
	<span class="bar" aria-hidden="true"></span>
	<span class="body">
		<span class="time">{timeRange(o)}</span>
		<strong>{o.event.title}</strong>
		{#if o.event.location}<span class="place">{o.event.location}</span>{/if}
	</span>
	{#if o.event.participants.length > 0}
		<span class="who">
			{#each o.event.participants.slice(0, 3) as p (p)}
				<Avatar id={p} name={people.nameOf(p) || '?'} size={24} />
			{/each}
		</span>
	{/if}
</a>

<style>
	.row {
		display: flex;
		align-items: center;
		gap: 10px;
		padding: 10px var(--space) 10px 10px;
		min-height: 56px;
		color: var(--text-muted);
		text-decoration: none;
	}

	.bar {
		align-self: stretch;
		flex: none;
		width: 4px;
		border-radius: 2px;
		background: var(--event-color);
	}

	.body {
		flex: 1;
		min-width: 0;
		display: grid;
		font-size: 13px;
	}

	strong {
		color: var(--text);
		font-size: 16px;
		font-weight: 600;
		overflow-wrap: anywhere;
	}

	.place {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.who {
		display: flex;
		flex: none;
	}

	.who > :global(* + *) {
		margin-left: -6px;
	}
</style>
