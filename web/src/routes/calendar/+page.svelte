<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { t, tp } from '#lib/i18n/index.svelte.js';
	import { BIRTHDAY_COLOR, BIRTHDAYS, birthdayEvents, type Birthday } from '#lib/calendar/birthdays.js';
	import { dayHeading, monthTitle, weekdayName } from '#lib/calendar/format.js';
	import { hiddenCalendars } from '#lib/calendar/hidden.svelte.js';
	import { nextOccurrenceAfter, occurrencesBetween, type Occurrence } from '#lib/calendar/occurrences.js';
	import { addDays, formatWall, isWall, parseWall, today, weekday } from '#lib/calendar/time.js';
	import { listSync } from '#lib/lists/sync.svelte.js';
	import { people } from '#lib/people.svelte.js';
	import { session } from '#lib/session.svelte.js';
	import EventRow from '#lib/calendar/EventRow.svelte';
	import MonthScroller from '#lib/calendar/MonthScroller.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import SyncStatus from '#lib/lists/SyncStatus.svelte';

	const AGENDA_STEP = 42;

	$effect(() => {
		people.load();
	});

	// The view and the selected day live in the URL, so going back to the calendar restores them.
	const view = $derived(page.url.searchParams.get('view') === 'month' ? 'month' : 'agenda');
	const dayParam = () => {
		const day = page.url.searchParams.get('day')?.slice(0, 10);
		return isWall(day) ? day : today();
	};
	const selected = $derived(dayParam());

	function navigate(params: Record<string, string>) {
		const query = new URLSearchParams(page.url.search);
		for (const [k, v] of Object.entries(params)) query.set(k, v);
		void goto(`${page.url.pathname}?${query}`, { replace: true, reset: false });
	}

	const calendars = $derived([...listSync.calendar.calendars.values()].sort((a, b) => a.name.localeCompare(b.name)));
	const colorOf = (id: string) => (id === BIRTHDAYS ? BIRTHDAY_COLOR : (listSync.calendar.calendars.get(id)?.color ?? 'var(--calendar)'));
	const shown = $derived([...listSync.calendar.events.values()].filter((e) => !hiddenCalendars.ids.has(e.calendarId)));

	const birthdays = $derived.by((): Birthday[] => {
		const me = session.me;
		const out = people.list.filter((p) => p.birthdate && p.id !== me?.id).map((p) => ({ personId: p.id, birthdate: p.birthdate! }));
		if (me?.birthdate) out.push({ personId: me.id, birthdate: me.birthdate });
		return out;
	});
	const birthdayTitle = (id: string, age: number) =>
		age > 0 ? tp('calendar.birthday', age, { name: people.nameOf(id) }) : t('calendar.birth', { name: people.nameOf(id) });

	/** Events to expand between two dates, with the birthdays of those years unless hidden. */
	function eventsBetween(from: Date, to: Date) {
		if (hiddenCalendars.ids.has(BIRTHDAYS) || birthdays.length === 0) return shown;
		return [...shown, ...birthdayEvents(birthdays, from.getFullYear(), to.getFullYear(), birthdayTitle)];
	}
	const chips = $derived([
		...calendars,
		...(birthdays.length > 0 ? [{ id: BIRTHDAYS, name: t('calendar.birthdays'), color: BIRTHDAY_COLOR }] : [])
	]);
	const canAdd = $derived(calendars.some((c) => c.canAddEvents));

	const localDay = (d: Date) => formatWall({ y: d.getFullYear(), m: d.getMonth() + 1, d: d.getDate(), h: 0, min: 0 }, true);
	const midnight = (date: string) => {
		const w = parseWall(date);
		return new Date(w.y, w.m - 1, w.d);
	};

	/** Occurrences grouped by the local days they cover. */
	function byDay(from: string, days: number): Map<string, Occurrence[]> {
		const out = new Map<string, Occurrence[]>();
		const start = midnight(from);
		const end = midnight(addDays(from, days));
		for (const o of occurrencesBetween(eventsBetween(start, end), start, end)) {
			let day = localDay(o.start < midnight(from) ? midnight(from) : o.start);
			const last = o.allDay ? o.endWall : localDay(new Date(o.end.getTime() - 1));
			for (let i = 0; day <= last && i < days; i++, day = addDays(day, 1)) {
				if (!out.has(day)) out.set(day, []);
				out.get(day)!.push(o);
			}
		}
		return out;
	}

	// --- Agenda ---------------------------------------------------------------------------------

	let agendaDays = $state(AGENDA_STEP);
	const agenda = $derived(view === 'agenda' ? [...byDay(today(), agendaDays)].filter(([d]) => d >= today()) : []);
	const nextLater = $derived.by(() => {
		if (view !== 'agenda') return null;
		const after = midnight(addDays(today(), agendaDays));
		return nextOccurrenceAfter(eventsBetween(after, new Date(after.getFullYear() + 1, 11, 31)), after);
	});

	/** Shows more days, reaching at least the next event however far it is. */
	function showMore() {
		if (!nextLater) return;
		const days = Math.ceil((nextLater.getTime() - midnight(today()).getTime()) / 86_400_000) + 1;
		agendaDays = Math.max(agendaDays + AGENDA_STEP, days + AGENDA_STEP);
	}

	// --- Month ----------------------------------------------------------------------------------

	let scroller = $state<MonthScroller>();
	let visible = $state(parseWall(dayParam()));
	let range = $state({ from: today(), days: 0 });
	const monthEvents = $derived(view === 'month' && range.days > 0 ? byDay(range.from, range.days) : new Map<string, Occurrence[]>());
	const dayEvents = $derived(monthEvents.get(selected) ?? []);

	function dots(day: string): string[] {
		return [...new Set((monthEvents.get(day) ?? []).map((o) => colorOf(o.event.calendarId)))].slice(0, 3);
	}

	function goToday() {
		navigate({ day: today() });
		void scroller?.scrollToMonth(parseWall(today()));
	}
</script>

<div class="title-row">
	<h1 class="page-title">{t('nav.calendar')}</h1>
	{#if canAdd}
		<a class="button small" href="/calendar/new?date={view === 'month' ? selected : today()}">+ {t('calendar.newEvent')}</a>
	{/if}
</div>
<SyncStatus />

<div class="toolbar">
	<div class="segmented" role="group">
		<button aria-pressed={view === 'agenda'} onclick={() => navigate({ view: 'agenda' })}>{t('calendar.view.agenda')}</button>
		<button aria-pressed={view === 'month'} onclick={() => navigate({ view: 'month' })}>{t('calendar.view.month')}</button>
	</div>
	<a class="manage" href="/calendar/calendars">{t('calendar.manage')} <Icon name="chevron" size={16} /></a>
</div>

{#if chips.length > 1}
	<div class="chips">
		{#each chips as c (c.id)}
			<button
				class="chip"
				aria-pressed={!hiddenCalendars.ids.has(c.id)}
				aria-label={t('calendar.toggle', { name: c.name })}
				style:--chip-color={c.color}
				onclick={() => hiddenCalendars.toggle(c.id)}
			>
				<span class="dot"></span>{c.name}
			</button>
		{/each}
	</div>
{/if}

{#if listSync.ready && calendars.length === 0}
	<p class="hint">{t('calendar.noCalendars')}</p>
	<a class="button" href="/calendar/calendars?new=1">{t('calendar.newCalendar')}</a>
{:else if view === 'agenda'}
	{#if agenda.length === 0 && listSync.ready}
		<p class="hint">{t('calendar.noEvents')}</p>
	{/if}
	{#each agenda as [day, occs] (day)}
		<section class="day">
			<h2>{dayHeading(day)}</h2>
			<ul class="card list">
				{#each occs as o (o.event.id + o.startWall)}
					<li><EventRow {o} color={colorOf(o.event.calendarId)} /></li>
				{/each}
			</ul>
		</section>
	{/each}
	{#if listSync.ready}
		<div class="actions center">
			<button class="button secondary small" onclick={showMore} disabled={!nextLater}>{t('calendar.showMore')}</button>
		</div>
	{/if}
{:else}
	<div class="month-head">
		<button class="nav" aria-label={t('calendar.previousMonth')} onclick={() => scroller?.step(-1)}>‹</button>
		<h2 aria-live="polite">{monthTitle(visible.y, visible.m)}</h2>
		<button class="nav" aria-label={t('calendar.nextMonth')} onclick={() => scroller?.step(1)}>›</button>
		<button class="button secondary small" onclick={goToday}>{t('calendar.today')}</button>
	</div>
	<MonthScroller bind:this={scroller} bind:visible bind:range {selected} {dots} onselect={(day) => navigate({ day })} />
	<section class="day">
		<h2>{dayHeading(selected)}</h2>
		{#if dayEvents.length === 0}
			<p class="hint">{t('calendar.noEventsDay')}</p>
		{:else}
			<ul class="card list">
				{#each dayEvents as o (o.event.id + o.startWall)}
					<li><EventRow {o} color={colorOf(o.event.calendarId)} /></li>
				{/each}
			</ul>
		{/if}
	</section>
{/if}

<style>
	.title-row,
	.toolbar,
	.month-head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
	}

	.segmented {
		display: inline-flex;
		padding: 3px;
		border-radius: 999px;
		background: var(--border);
	}

	.segmented button {
		min-height: 36px;
		padding: 0 16px;
		border: 0;
		border-radius: 999px;
		background: transparent;
		color: var(--text-muted);
		font: inherit;
		font-size: 14px;
	}

	.segmented button[aria-pressed='true'] {
		background: var(--surface);
		color: var(--text);
		font-weight: 600;
		box-shadow: 0 1px 3px rgb(0 0 0 / 10%);
	}

	.manage {
		display: inline-flex;
		align-items: center;
		color: var(--text-muted);
		font-size: 14px;
		text-decoration: none;
	}

	.chips {
		display: flex;
		gap: 8px;
		overflow-x: auto;
		padding-bottom: 2px;
	}

	.chip {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		flex: none;
		min-height: 34px;
		padding: 0 12px;
		border: 1px solid var(--border);
		border-radius: 999px;
		background: var(--surface);
		color: var(--text);
		font: inherit;
		font-size: 14px;
	}

	.chip[aria-pressed='false'] {
		color: var(--text-muted);
		text-decoration: line-through;
	}

	.dot {
		width: 10px;
		height: 10px;
		border-radius: 50%;
		background: var(--chip-color);
	}

	.chip[aria-pressed='false'] .dot {
		background: transparent;
		box-shadow: inset 0 0 0 2px var(--chip-color);
	}

	.day h2,
	.month-head h2 {
		margin: 0 0 8px;
		font-size: 15px;
		font-weight: 600;
	}

	.day h2::first-letter,
	.month-head h2::first-letter {
		text-transform: uppercase;
	}

	.month-head h2 {
		flex: 1;
		margin: 0;
		font-size: 17px;
	}

	.nav {
		width: 40px;
		height: 40px;
		border: 0;
		border-radius: 50%;
		background: transparent;
		color: var(--text);
		font-size: 24px;
	}

	.center {
		justify-content: center;
	}
</style>
