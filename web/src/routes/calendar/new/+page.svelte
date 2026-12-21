<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { t } from '#lib/i18n/index.svelte.js';
	import EventForm from '#lib/calendar/EventForm.svelte';
	import { allFields, newValues, type EventValues } from '#lib/calendar/form.js';
	import { deviceZone, isWall, today } from '#lib/calendar/time.js';
	import { listSync } from '#lib/lists/sync.svelte.js';
	import { people } from '#lib/people.svelte.js';
	import { session } from '#lib/session.svelte.js';

	$effect(() => {
		people.load();
	});

	// The user's own calendars first: the first one is the default.
	const choices = $derived(
		[...listSync.calendar.calendars.values()]
			.filter((c) => c.canAddEvents)
			.sort((a, b) => Number(b.canManage) - Number(a.canManage) || a.name.localeCompare(b.name))
	);
	const day = page.url.searchParams.get('date')?.slice(0, 10);
	const date = isWall(day) ? day : today();
	let values = $state<EventValues | null>(null);

	// The form starts once the calendars are loaded from the device.
	$effect(() => {
		if (!values && choices.length > 0 && session.me) values = newValues(choices[0].id, date, session.me.id);
	});

	async function create() {
		if (!values) return;
		const id = crypto.randomUUID();
		const v = $state.snapshot(values);
		await listSync.mutate({ type: 'createEvent', targetId: id, ...allFields(v, deviceZone()), alarms: v.alarms });
		await goto(`/calendar/event/${id}`, { replace: true });
	}
</script>

<a class="back" href="/calendar">‹ {t('nav.calendar')}</a>
<h1 class="page-title">{t('calendar.newEvent')}</h1>

{#if values}
	<EventForm
		bind:values
		calendars={choices}
		canShare={true}
		repeats={true}
		alarms={true}
		submitLabel={t('calendar.event.add')}
		onsubmit={create}
		oncancel={() => history.back()}
	/>
{:else if listSync.ready}
	<p class="hint">{t('calendar.noCalendars')}</p>
	<a class="button" href="/calendar/calendars?new=1">{t('calendar.newCalendar')}</a>
{/if}
