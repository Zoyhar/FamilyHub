<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.js';
	import { alarmChoices, alarmLabel, MAX_ALARMS } from './alarms.js';

	let { value, allDay, onchange }: { value: number[]; allDay: boolean; onchange: (value: number[]) => void } = $props();

	const toggle = (m: number) => onchange(value.includes(m) ? value.filter((x) => x !== m) : [...value, m]);
</script>

<div class="alarms" role="group" aria-label={t('alarm.title')}>
	{#each alarmChoices(value, allDay) as m (m)}
		{@const on = value.includes(m)}
		<button type="button" aria-pressed={on} disabled={!on && value.length >= MAX_ALARMS} onclick={() => toggle(m)}>{alarmLabel(m, allDay)}</button>
	{/each}
</div>

<style>
	.alarms {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}

	button {
		min-height: 40px;
		padding: 0 14px;
		border: 1px solid var(--border);
		border-radius: 999px;
		background: var(--surface);
		color: var(--text);
		font: inherit;
		font-size: 15px;
	}

	button[aria-pressed='true'] {
		border-color: var(--accent);
		background: var(--accent);
		color: var(--accent-contrast);
	}

	button:disabled {
		opacity: 0.5;
	}
</style>
