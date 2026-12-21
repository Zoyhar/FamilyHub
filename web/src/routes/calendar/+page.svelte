<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { t } from '#lib/i18n/index.svelte.js';
	import { dayHeading, monthTitle, weekdayName } from '#lib/calendar/format.js';
	import { hiddenCalendars } from '#lib/calendar/hidden.svelte.js';
	import { occurrencesBetween, type Occurrence } from '#lib/calendar/occurrences.js';
	import { addDays, formatWall, parseWall, today, weekday } from '#lib/calendar/time.js';
	import { listSync } from '#lib/lists/sync.svelte.js';
	import { people } from '#lib/people.svelte.js';
	import EventRow from '#lib/calendar/EventRow.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import SyncStatus from '#lib/lists/SyncStatus.svelte';

	const AGENDA_STEP = 42;

	$effect(() => {
		people.load();
	});

	// The view and the selected day live in the URL, so going back to the calendar restores them.
	const view = $derived(page.url.searchParams.get('view') === 'month' ? 'month' : 'agenda');
	const selected = $derived(page.url.searchParams.get('day') ?? today());

	function navigate(params: Record<string, string>) {
		const query = new URLSearchParams(page.url.search);
		for (const [k, v] of Object.entries(params)) query.set(k, v);
		void goto(`${page.url.pathname}?${query}`, { replace: true, reset: false });
	}

	const calendars = $derived([...listSync.calendar.calendars.values()].sort((a, b) => a.name.localeCompare(b.name)));
	const colorOf = (id: string) => listSync.calendar.calendars.get(id)?.color ?? 'var(--calendar)';
	const shown = $derived([...listSync.calendar.events.values()].filter((e) => !hiddenCalendars.ids.has(e.calendarId)));
	const canAdd = $derived(calendars.some((c) => c.canAddEvents));

	const localDay = (d: Date) => formatWall({ y: d.getFullYear(), m: d.getMonth() + 1, d: d.getDate(), h: 0, min: 0 }, true);
	const midnight = (date: string) => {
		const w = parseWall(date);
		return new Date(w.y, w.m - 1, w.d);
	};

	/** Occurrences grouped by the local days they cover. */
	function byDay(from: string, days: number): Map<string, Occurrence[]> {
		const out = new Map<string, Occurrence[]>();
		for (const o of occurrencesBetween(shown, midnight(from), midnight(addDays(from, days)))) {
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

	// --- Month ----------------------------------------------------------------------------------

	const month = $derived(parseWall(selected));
	const gridStart = $derived.by(() => {
		const first = formatWall({ ...month, d: 1, h: 0, min: 0 }, true);
		return addDays(first, -weekday(first));
	});
	const grid = $derived(Array.from({ length: 42 }, (_, i) => addDays(gridStart, i)));
	const monthEvents = $derived(view === 'month' ? byDay(gridStart, 42) : new Map<string, Occurrence[]>());
	const dayEvents = $derived(monthEvents.get(selected) ?? []);

	function shiftMonth(delta: number) {
		const d = new Date(month.y, month.m - 1 + delta, 1);
		navigate({ day: formatWall({ y: d.getFullYear(), m: d.getMonth() + 1, d: 1, h: 0, min: 0 }, true) });
	}

	function dots(day: string): string[] {
		return [...new Set((monthEvents.get(day) ?? []).map((o) => colorOf(o.event.calendarId)))].slice(0, 3);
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

{#if calendars.length > 1}
	<div class="chips">
		{#each calendars as c (c.id)}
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
			<button class="button secondary small" onclick={() => (agendaDays += AGENDA_STEP)}>{t('calendar.showMore')}</button>
		</div>
	{/if}
{:else}
	<div class="month-head">
		<button class="nav" aria-label={t('calendar.previousMonth')} onclick={() => shiftMonth(-1)}>‹</button>
		<h2>{monthTitle(month.y, month.m)}</h2>
		<button class="nav" aria-label={t('calendar.nextMonth')} onclick={() => shiftMonth(1)}>›</button>
		<button class="button secondary small" onclick={() => navigate({ day: today() })}>{t('calendar.today')}</button>
	</div>
	<div class="grid" role="grid">
		<div class="weekdays" role="row">
			{#each Array.from({ length: 7 }, (_, i) => i) as i (i)}
				<span role="columnheader" title={weekdayName(i)}>{weekdayName(i, 'narrow')}</span>
			{/each}
		</div>
		{#each Array.from({ length: 6 }, (_, w) => grid.slice(w * 7, w * 7 + 7)) as week, w (w)}
			<div class="week" role="row">
				{#each week as day (day)}
					<button
						role="gridcell"
						class="cell"
						class:other={parseWall(day).m !== month.m}
						class:today={day === today()}
						aria-selected={day === selected}
						aria-label={dayHeading(day)}
						onclick={() => navigate({ day })}
					>
						<span class="num">{parseWall(day).d}</span>
						<span class="dots">
							{#each dots(day) as color (color)}<span style:background={color}></span>{/each}
						</span>
					</button>
				{/each}
			</div>
		{/each}
	</div>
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

	.grid {
		display: grid;
		gap: 2px;
	}

	.weekdays,
	.week {
		display: grid;
		grid-template-columns: repeat(7, 1fr);
		gap: 2px;
	}

	.weekdays span {
		text-align: center;
		color: var(--text-muted);
		font-size: 12px;
		text-transform: uppercase;
	}

	.cell {
		display: grid;
		justify-items: center;
		align-content: start;
		gap: 3px;
		min-height: 48px;
		padding: 6px 0;
		border: 0;
		border-radius: var(--radius-small);
		background: var(--surface);
		color: var(--text);
		font: inherit;
	}

	.cell.other {
		background: transparent;
		color: var(--text-muted);
	}

	.cell.today .num {
		display: grid;
		place-items: center;
		width: 26px;
		height: 26px;
		margin: -3px 0;
		border-radius: 50%;
		background: var(--accent);
		color: #fff;
		font-weight: 600;
	}

	.cell[aria-selected='true'] {
		box-shadow: inset 0 0 0 2px var(--accent);
	}

	.num {
		font-size: 15px;
	}

	.dots {
		display: flex;
		gap: 3px;
		min-height: 6px;
	}

	.dots span {
		width: 6px;
		height: 6px;
		border-radius: 50%;
	}

	.center {
		justify-content: center;
	}
</style>
