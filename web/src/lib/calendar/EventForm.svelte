<script lang="ts">
	import { t, tp } from '#lib/i18n/index.svelte.js';
	import { people } from '#lib/people.svelte.js';
	import { session } from '#lib/session.svelte.js';
	import AudiencePicker from '#lib/components/AudiencePicker.svelte';
	import Avatar from '#lib/components/Avatar.svelte';
	import AlarmPicker from './AlarmPicker.svelte';
	import { defaultAlarms } from './alarms.js';
	import LocationField from './LocationField.svelte';
	import type { CalendarMeta } from './apply.js';
	import { weekdayName } from './format.js';
	import { endsBeforeStart, isValid, MAX_DATE, MIN_DATE, moveStart, wallsOf, type EventValues } from './form.js';
	import { nthWeekday, type Freq } from './rules.js';
	import { deviceZone, isWall, parseWall, today, weekday } from './time.js';

	let {
		values = $bindable(),
		calendars,
		canShare,
		repeats,
		alarms = false,
		zone = deviceZone(),
		submitLabel,
		onsubmit,
		oncancel
	}: {
		values: EventValues;
		calendars: CalendarMeta[];
		canShare: boolean;
		repeats: boolean;
		/** Asks for the user's own alarms: only for a new event. */
		alarms?: boolean;
		/** The zone the times are in. */
		zone?: string;
		submitLabel: string;
		onsubmit: () => Promise<void>;
		oncancel: () => void;
	} = $props();

	const freqs: Freq[] = ['none', 'daily', 'weekly', 'monthly', 'yearly'];
	const me = $derived(session.me);
	const everyone = $derived(me ? [{ id: me.id, displayName: me.displayName }, ...people.list] : people.list);
	const backwards = $derived(endsBeforeStart(values));
	// While a date is being typed or was cleared, its input is empty.
	const startDay = $derived(isWall(values.startDate) ? values.startDate : today());

	let previous = $state.snapshot(values);
	function startChanged() {
		if (!isWall(wallsOf(values).start)) return;
		moveStart(previous, values);
		previous = $state.snapshot(values);
	}

	function toggleParticipant(id: string) {
		values.participants = values.participants.includes(id)
			? values.participants.filter((p) => p !== id)
			: [...values.participants, id];
	}

	function toggleDay(d: number) {
		const days = values.repeat.weekdays;
		values.repeat.weekdays = days.includes(d) ? days.filter((x) => x !== d) : [...days, d];
	}

	let busy = $state(false);
	async function submit(event: SubmitEvent) {
		event.preventDefault();
		if (busy || !isValid(values)) return;
		busy = true;
		try {
			await onsubmit();
		} finally {
			busy = false;
		}
	}
</script>

<form class="card form" onsubmit={submit}>
	<label class="field">
		{t('calendar.event.title')}
		<input bind:value={values.title} placeholder={t('calendar.event.titlePlaceholder')} maxlength="200" required />
	</label>

	{#if calendars.length > 1 || !calendars.some((c) => c.id === values.calendarId)}
		<label class="field">
			{t('calendar.event.calendar')}
			<select bind:value={values.calendarId} disabled={!canShare}>
				{#each calendars as c (c.id)}<option value={c.id}>{c.name}</option>{/each}
			</select>
		</label>
	{/if}

	<label class="switch">
		<input type="checkbox" bind:checked={values.allDay} onchange={() => values.alarms.length > 0 && (values.alarms = defaultAlarms(values.allDay))} />
		{t('calendar.event.allDay')}
	</label>

	<div class="pair">
		<label class="field">
			{t('calendar.event.starts')}
			<input type="date" bind:value={values.startDate} onchange={startChanged} min={MIN_DATE} max={MAX_DATE} required />
		</label>
		{#if !values.allDay}
			<label class="field time">
				<span class="sr-only">{t('calendar.event.starts')}</span>
				<input type="time" bind:value={values.startTime} onchange={startChanged} required />
			</label>
		{/if}
	</div>
	<div class="pair">
		<label class="field">
			{t('calendar.event.ends')}
			<input type="date" bind:value={values.endDate} min={values.startDate} max={MAX_DATE} required />
		</label>
		{#if !values.allDay}
			<label class="field time">
				<span class="sr-only">{t('calendar.event.ends')}</span>
				<input type="time" bind:value={values.endTime} required />
			</label>
		{/if}
	</div>
	{#if !values.allDay && zone !== deviceZone()}<p class="hint">{t('calendar.event.otherZone', { zone })}</p>{/if}
	{#if backwards}<p class="error" role="alert">{t('calendar.event.endBeforeStart')}</p>{/if}

	{#if repeats}
		<label class="field">
			{t('calendar.event.repeat')}
			<select bind:value={values.repeat.freq} onchange={() => (values.repeat.custom = null)}>
				{#if values.repeat.custom}<option value={values.repeat.freq}>{t('calendar.describe.custom')}</option>{/if}
				{#each freqs as f (f)}<option value={f}>{t(`calendar.repeat.${f}`)}</option>{/each}
			</select>
		</label>
		{#if values.repeat.custom}
			<p class="hint">{t('calendar.repeat.custom')}</p>
		{:else if values.repeat.freq !== 'none'}
			<div class="repeat">
				<label class="field inline">
					{t(values.repeat.freq === 'weekly' ? 'calendar.repeat.intervalWeeks' : 'calendar.repeat.interval')}
					<input type="number" min="1" max="99" bind:value={values.repeat.interval} />
					{tp(`calendar.unit.${values.repeat.freq}`, values.repeat.interval || 1)}
				</label>
				{#if values.repeat.freq === 'weekly'}
					<div class="field">
						{t('calendar.repeat.onDays')}
						<div class="days">
							{#each Array.from({ length: 7 }, (_, i) => i) as d (d)}
								<button type="button" aria-pressed={values.repeat.weekdays.includes(d)} aria-label={weekdayName(d)} onclick={() => toggleDay(d)}>
									{weekdayName(d, 'narrow')}
								</button>
							{/each}
						</div>
					</div>
				{/if}
				{#if values.repeat.freq === 'monthly'}
					<div class="field">
						<label class="radio"><input type="radio" value="day" bind:group={values.repeat.monthly} />{t('calendar.repeat.byDate', { day: parseWall(startDay).d })}</label>
						<label class="radio">
							<input type="radio" value="weekday" bind:group={values.repeat.monthly} />
							{t('calendar.repeat.byWeekday', { nth: t(`calendar.nth.${nthWeekday(startDay)}` as 'calendar.nth.1'), weekday: weekdayName(weekday(startDay)) })}
						</label>
					</div>
				{/if}
				<label class="field">
					{t('calendar.repeat.stops')}
					<select bind:value={values.repeat.ends}>
						<option value="never">{t('calendar.repeat.never')}</option>
						<option value="until">{t('calendar.repeat.onDate')}</option>
						<option value="count">{t('calendar.repeat.afterCount')}</option>
					</select>
				</label>
				{#if values.repeat.ends === 'until'}
					<label class="field">{t('calendar.repeat.lastDate')}<input type="date" bind:value={values.repeat.until} min={values.startDate} max={MAX_DATE} required /></label>
				{:else if values.repeat.ends === 'count'}
					<label class="field">{t('calendar.repeat.count')}<input type="number" min="1" max="999" bind:value={values.repeat.count} /></label>
				{/if}
			</div>
		{/if}
	{/if}

	<div class="field">
		{t('calendar.event.participants')}
		<div class="people">
			{#each everyone as p (p.id)}
				<button type="button" class="person" aria-pressed={values.participants.includes(p.id)} onclick={() => toggleParticipant(p.id)}>
					<Avatar id={p.id} name={p.displayName} size={24} />{p.id === me?.id ? t('lists.me') : p.displayName}
				</button>
			{/each}
		</div>
	</div>

	<LocationField bind:location={values.location} bind:place={values.place} />
	<label class="field">
		{t('calendar.event.notes')}
		<textarea bind:value={values.notes} rows="3" maxlength="5000"></textarea>
	</label>

	{#if alarms}
		<div class="field">
			{t('alarm.title')}
			<AlarmPicker value={values.alarms} allDay={values.allDay} onchange={(v) => (values.alarms = v)} />
		</div>
	{/if}

	<div class="field">
		{t('calendar.event.visibility')}
		{#if canShare}
			<label class="radio"><input type="radio" value={false} bind:group={values.customAudience} />{t('calendar.event.sameAsCalendar')}</label>
			<label class="radio"><input type="radio" value={true} bind:group={values.customAudience} />{t('calendar.event.chosen')}</label>
			{#if values.customAudience}<AudiencePicker bind:value={values.audience} />{/if}
		{:else}
			<p class="hint">{t('calendar.event.readOnlyVisibility')}</p>
		{/if}
	</div>

	<div class="actions">
		<button class="button" type="submit" disabled={busy || !values.title.trim() || backwards}>{submitLabel}</button>
		<button class="button secondary" type="button" onclick={oncancel}>{t('common.cancel')}</button>
	</div>
</form>

<style>
	.pair {
		display: grid;
		grid-template-columns: 1fr auto;
		gap: 10px;
		align-items: end;
	}

	.time input {
		width: 7.5em;
	}

	.switch,
	.radio {
		display: flex;
		align-items: center;
		gap: 10px;
		min-height: 40px;
	}

	.switch input,
	.radio input {
		width: 20px;
		height: 20px;
		accent-color: var(--accent);
	}

	.repeat {
		display: grid;
		gap: 12px;
		padding-left: 12px;
		border-left: 3px solid var(--border);
	}

	.inline {
		display: flex;
		align-items: center;
		gap: 8px;
	}

	.inline input {
		width: 4.5em;
	}

	.days {
		display: flex;
		gap: 6px;
		flex-wrap: wrap;
	}

	.days button {
		width: 38px;
		height: 38px;
		border: 1px solid var(--border);
		border-radius: 50%;
		background: var(--surface);
		color: var(--text);
		font: inherit;
		text-transform: uppercase;
	}

	.days button[aria-pressed='true'],
	.person[aria-pressed='true'] {
		border-color: var(--accent);
		background: var(--accent-soft);
		color: var(--accent);
		font-weight: 600;
	}

	.people {
		display: flex;
		gap: 6px;
		flex-wrap: wrap;
	}

	.person {
		display: inline-flex;
		max-width: 100%;
		overflow-wrap: anywhere;
		text-align: left;
		align-items: center;
		gap: 6px;
		min-height: 36px;
		padding: 0 12px 0 6px;
		border: 1px solid var(--border);
		border-radius: 999px;
		background: var(--surface);
		color: var(--text);
		font: inherit;
		font-size: 14px;
	}

	textarea {
		font: inherit;
		padding: 10px 12px;
		border-radius: var(--radius-small);
		border: 1px solid var(--border);
		background: var(--bg);
		color: var(--text);
		resize: vertical;
	}

	.sr-only {
		position: absolute;
		width: 1px;
		height: 1px;
		overflow: hidden;
		clip-path: inset(50%);
	}
</style>
