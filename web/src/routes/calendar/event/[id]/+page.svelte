<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { t } from '#lib/i18n/index.svelte.js';
	import { dayHeading, describeRule, mapsUrl, timeRange } from '#lib/calendar/format.js';
	import { occurrencesBetween, type Occurrence } from '#lib/calendar/occurrences.js';
	import { splitRule } from '#lib/calendar/rules.js';
	import { listSync } from '#lib/lists/sync.svelte.js';
	import { people } from '#lib/people.svelte.js';
	import { session } from '#lib/session.svelte.js';
	import Feedback from '#lib/lists/Feedback.svelte';
	import Avatar from '#lib/components/Avatar.svelte';
	import ScopeChoice, { type Scope } from '#lib/calendar/ScopeChoice.svelte';
	import SyncStatus from '#lib/lists/SyncStatus.svelte';

	$effect(() => {
		people.load();
	});

	const event = $derived(listSync.calendar.events.get(page.params.id ?? ''));
	const series = $derived(event?.recurrenceOf ? listSync.calendar.events.get(event.recurrenceOf) : event);
	const at = $derived(page.url.searchParams.get('at'));
	const repeating = $derived(!!series?.rrule);
	const calendar = $derived(event ? listSync.calendar.calendars.get(event.calendarId) : undefined);

	/** The occurrence shown: the one at `at` for a series, or the event itself. */
	const occurrence = $derived.by((): Occurrence | undefined => {
		if (!event) return undefined;
		const wall = event.recurrenceOf ? event.start : (at ?? event.start);
		const startOf = (w: string) => new Date(w.length === 10 ? `${w}T00:00` : w);
		const from = new Date(startOf(wall).getTime() - 2 * 86_400_000);
		const to = new Date(startOf(wall).getTime() + 2 * 86_400_000);
		const occs = occurrencesBetween([event], from, to);
		return occs.find((o) => o.startWall === wall) ?? occs[0];
	});
	const recurrenceId = $derived(event?.recurrenceOf ? event.recurrenceId : repeating ? (at ?? event?.start ?? null) : null);

	// Comments and photos of a repeating event belong to one occurrence and travel with the series.
	const feedbackOf = $derived(repeating ? series : event);
	const photos = $derived(feedbackOf?.photos.filter((p) => p.recurrenceId === recurrenceId) ?? []);
	const comments = $derived(feedbackOf?.comments.filter((c) => c.recurrenceId === recurrenceId) ?? []);

	let asking = $state(false);

	async function remove(scope: Scope | null) {
		asking = false;
		if (!event || !series) return;
		if (!scope) {
			if (!confirm(t('calendar.confirmDelete', { title: event.title }))) return;
			await listSync.mutate({ type: 'deleteEvent', targetId: event.id });
		} else if (scope === 'this') {
			await listSync.mutate({ type: 'excludeOccurrence', targetId: series.id, recurrenceId: recurrenceId! });
		} else if (scope === 'all' || recurrenceId === series.start) {
			await listSync.mutate({ type: 'deleteEvent', targetId: series.id });
		} else {
			await listSync.mutate({ type: 'updateEvent', targetId: series.id, rrule: splitRule(series.rrule!, series.start, recurrenceId!).before });
		}
		await goto('/calendar', { replace: true });
	}

	function edit(scope: Scope | null) {
		asking = false;
		if (!event) return;
		const q = new URLSearchParams();
		if (scope) q.set('scope', scope);
		if (recurrenceId && !event.recurrenceOf) q.set('at', recurrenceId);
		void goto(`/calendar/event/${event.id}/edit${q.size ? `?${q}` : ''}`);
	}

	let pending = $state<'edit' | 'delete' | null>(null);
	function ask(what: 'edit' | 'delete') {
		if (!repeating) return what === 'edit' ? edit(null) : remove(null);
		pending = what;
		asking = true;
	}

	// "This and following" would create a new series; a private series stays the creator's to split.
	const scopes = $derived<Scope[]>(series && series.customAudience && !series.canShare ? ['this', 'all'] : ['this', 'following', 'all']);
</script>

<a class="back" href="/calendar">‹ {t('nav.calendar')}</a>

{#if event && occurrence}
	<div class="head" style:--event-color={calendar?.color}>
		<h1 class="page-title">{event.title}</h1>
		<p class="when">{dayHeading(occurrence.startWall.slice(0, 10))} · {timeRange(occurrence)}</p>
		{#if series?.rrule}<p class="hint">{describeRule(series.rrule, series.start)}</p>{/if}
		{#if calendar}<p class="cal"><span class="dot"></span>{t('calendar.inCalendar', { name: calendar.name })}</p>{/if}
	</div>
	<SyncStatus />

	{#if event.location}
		<section class="section">
			<h2>{t('calendar.event.location')}</h2>
			{#if event.place}
				<a class="place" href={mapsUrl(event.place)} target="_blank" rel="noopener noreferrer">
					<strong>{event.location}</strong>
					{#if event.place.address !== event.location}<span>{event.place.address}</span>{/if}
					<span class="open">{t('calendar.place.openInMaps')}</span>
				</a>
			{:else}
				<p>{event.location}</p>
			{/if}
		</section>
	{/if}
	{#if event.participants.length > 0}
		<section class="section">
			<h2>{t('calendar.event.participants')}</h2>
			<ul class="people">
				{#each event.participants as p (p)}
					<li><Avatar id={p} name={people.nameOf(p) || '?'} size={28} />{people.nameOf(p)}</li>
				{/each}
			</ul>
		</section>
	{/if}
	{#if event.notes}
		<section class="section">
			<h2>{t('calendar.event.notes')}</h2>
			<p class="notes">{event.notes}</p>
		</section>
	{/if}
	<p class="hint">{t('calendar.addedBy', { name: people.nameOf(event.createdBy) || '?' })}</p>

	{#if asking}
		<ScopeChoice
			question={pending === 'edit' ? t('calendar.scope.editQuestion') : t('calendar.scope.deleteQuestion')}
			scopes={pending === 'delete' && !series?.canDelete ? [] : scopes}
			onchoose={(s) => (pending === 'edit' ? edit(s) : remove(s))}
			oncancel={() => (asking = false)}
		/>
	{:else}
		<div class="actions">
			<button class="button" onclick={() => ask('edit')}>{t('calendar.event.edit')}</button>
			{#if (repeating ? series : event)?.canDelete}
				<button class="button danger" onclick={() => ask('delete')}>{t('calendar.event.delete')}</button>
			{/if}
		</div>
	{/if}

	{#if feedbackOf}
		{@const target = feedbackOf.id}
		<Feedback
			{photos}
			{comments}
			canModerate={calendar?.ownerId === session.me?.id}
			addPhoto={(p) => listSync.addPhoto({ eventId: target, recurrenceId }, p)}
			addComment={(text) =>
				listSync.mutate({ type: 'addComment', targetId: crypto.randomUUID(), eventId: target, text, ...(recurrenceId ? { recurrenceId } : {}) })}
		/>
	{/if}
{:else if listSync.ready}
	<p class="error">{t('calendar.event.notFound')}</p>
{/if}

<style>
	.head {
		display: grid;
		gap: 4px;
		padding-left: 12px;
		border-left: 4px solid var(--event-color, var(--calendar));
	}

	.head p {
		margin: 0;
	}

	.when {
		font-weight: 600;
	}

	.when::first-letter {
		text-transform: uppercase;
	}

	.cal {
		display: flex;
		align-items: center;
		gap: 6px;
		color: var(--text-muted);
		font-size: 14px;
	}

	.dot {
		width: 10px;
		height: 10px;
		border-radius: 50%;
		background: var(--event-color);
	}

	h2 {
		margin: 0 0 4px;
		font-size: 14px;
		color: var(--text-muted);
		font-weight: 600;
	}

	.section p {
		margin: 0;
		overflow-wrap: anywhere;
	}

	.notes {
		white-space: pre-wrap;
	}

	.place {
		display: grid;
		gap: 2px;
		color: inherit;
		text-decoration: none;
		overflow-wrap: anywhere;
	}

	.place span {
		color: var(--text-muted);
		font-size: 14px;
	}

	.place .open {
		color: var(--accent);
		font-weight: 600;
	}

	.people {
		display: flex;
		flex-wrap: wrap;
		gap: 10px 16px;
		margin: 0;
		padding: 0;
		list-style: none;
	}

	.people li {
		display: flex;
		align-items: center;
		gap: 8px;
	}
</style>
