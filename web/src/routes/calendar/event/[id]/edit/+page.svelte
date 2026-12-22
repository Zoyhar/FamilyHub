<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { t } from '#lib/i18n/index.svelte.js';
	import EventForm from '#lib/calendar/EventForm.svelte';
	import { allFields, changedFields, valuesOf, type EventValues } from '#lib/calendar/form.js';
	import { splitRule } from '#lib/calendar/rules.js';
	import { occurrenceAt } from '#lib/calendar/occurrences.js';
	import { addMinutes, isWall, minutesBetween } from '#lib/calendar/time.js';
	import { listSync } from '#lib/lists/sync.svelte.js';
	import { people } from '#lib/people.svelte.js';

	$effect(() => {
		people.load();
	});

	const id = page.params.id ?? '';
	const scopeParam = page.url.searchParams.get('scope');
	const scope = scopeParam === 'this' || scopeParam === 'following' || scopeParam === 'all' ? scopeParam : null;
	const at0 = page.url.searchParams.get('at');
	const atParam = isWall(at0) ? at0 : null;

	let initial = $state<EventValues | null>(null);
	let values = $state<EventValues | null>(null);
	let setup = $state<{ repeats: boolean; canShare: boolean; at: string | null } | null>(null);

	// Freeze the form's starting point once: later syncs must not reset what the user is typing.
	$effect(() => {
		if (initial) return;
		const event = listSync.calendar.events.get(id);
		if (!event) return;
		const series = event.recurrenceOf ? listSync.calendar.events.get(event.recurrenceOf) : event;
		if (!series) return;
		const at = event.recurrenceOf ? event.recurrenceId : occurrenceAt(series, atParam).recurrenceId;
		const occurrenceEnd = (wall: string) => addMinutes(wall, minutesBetween(series.start, series.end));
		let v: EventValues;
		if (!scope || !series.rrule) {
			v = valuesOf(event);
			setup = { repeats: !event.recurrenceOf, canShare: event.canShare, at: null };
		} else if (scope === 'this') {
			v = event.recurrenceOf ? valuesOf(event, event.start, event.end, null) : valuesOf(series, at!, occurrenceEnd(at!), null);
			setup = { repeats: false, canShare: false, at };
		} else if (scope === 'following' && at && at !== series.start) {
			v = valuesOf(series, at, occurrenceEnd(at), splitRule(series.rrule, series.start, at).after);
			setup = { repeats: true, canShare: series.canShare, at };
		} else {
			v = valuesOf(series);
			setup = { repeats: true, canShare: series.canShare, at: null };
		}
		initial = v;
		values = structuredClone(v);
	});

	const choices = $derived.by(() => {
		const all = [...listSync.calendar.calendars.values()];
		return all.filter((c) => c.canAddEvents || c.id === initial?.calendarId);
	});

	async function save() {
		const event = listSync.calendar.events.get(id);
		if (!event || !initial || !values || !setup) return;
		const series = event.recurrenceOf ? listSync.calendar.events.get(event.recurrenceOf)! : event;
		const v = $state.snapshot(values);
		let target = event.id;

		if (!scope || !series.rrule || scope === 'all' || (scope === 'following' && !setup.at)) {
			target = scope ? series.id : event.id;
			const fields = changedFields(initial, v, setup.repeats, setup.canShare);
			if (Object.keys(fields).length > 0) await listSync.mutate({ type: 'updateEvent', targetId: target, ...fields });
		} else if (scope === 'this') {
			if (event.recurrenceOf) {
				const fields = changedFields(initial, v, false, false);
				if (Object.keys(fields).length > 0) await listSync.mutate({ type: 'updateEvent', targetId: event.id, ...fields });
			} else {
				target = crypto.randomUUID();
				const { calendarId: _c, customAudience: _a, audience: _p, ...fields } = allFields(v, series.timeZone, false);
				await listSync.mutate({ type: 'createEvent', targetId: target, recurrenceOf: series.id, recurrenceId: setup.at!, ...fields });
			}
		} else {
			// This and following: end the series just before, and start a new one here.
			target = crypto.randomUUID();
			const fields = allFields(v, series.timeZone);
			// Only its creator chooses who sees it: for anyone else, the new half stays as private.
			if (series.customAudience && !setup.canShare) Object.assign(fields, { customAudience: true, audience: series.audience });
			await listSync.mutate(
				{ type: 'updateEvent', targetId: series.id, rrule: splitRule(series.rrule!, series.start, setup.at!).before },
				{ type: 'createEvent', targetId: target, continuesEvent: series.id, ...fields }
			);
		}
		await goto(`/calendar/event/${target}`, { replace: true });
	}
</script>

<a class="back" href="/calendar/event/{id}{atParam ? `?at=${encodeURIComponent(atParam)}` : ''}">‹ {initial?.title ?? t('nav.calendar')}</a>
<h1 class="page-title">{t('calendar.event.edit')}</h1>

{#if values && setup}
	<EventForm
		bind:values
		calendars={choices}
		canShare={setup.canShare}
		repeats={setup.repeats}
		zone={listSync.calendar.events.get(id)?.timeZone}
		submitLabel={t('common.save')}
		onsubmit={save}
		oncancel={() => history.back()}
	/>
{:else if listSync.settled}
	<p class="error">{t('calendar.event.notFound')}</p>
{/if}
