<script lang="ts">
	import { onMount } from 'svelte';
	import { api, type NotificationSettings } from '#lib/api/client.js';
	import { messageFor } from '#lib/errors.js';
	import { t, tp } from '#lib/i18n/index.svelte.js';
	import { push } from '#lib/push.svelte.js';
	import PushPrompt from './PushPrompt.svelte';

	let settings = $state<NotificationSettings | null>(null);
	let morning = $state('09:00');
	let from = $state('22:00');
	let to = $state('07:00');
	let note = $state('');
	let error = $state('');

	onMount(async () => {
		try {
			show(await api.getNotificationSettings());
		} catch (e) {
			error = messageFor(e);
		}
	});

	function show(s: NotificationSettings) {
		settings = s;
		morning = s.morningAt;
		from = s.quietFrom ?? from;
		to = s.quietTo ?? to;
	}

	async function run(action: () => Promise<string>) {
		note = error = '';
		try {
			note = await action();
		} catch (e) {
			error = messageFor(e);
		}
	}

	function save(change: Partial<NotificationSettings>) {
		if (!settings) return;
		const before = settings;
		settings = { ...settings, ...change };
		void run(async () => {
			try {
				show(await api.updateNotificationSettings({ ...before, ...change }));
			} catch (e) {
				show(before);
				throw e;
			}
			return t('settings.saved');
		});
	}

	function saveHours() {
		// A cleared time input is empty: wait until both are complete.
		if (settings?.quietFrom && from && to) save({ quietFrom: from, quietTo: to });
	}

	function saveMorning() {
		if (morning) save({ morningAt: morning });
	}

	// The usual choices, plus any other value set through the API.
	const advance = $derived([...new Set([0, 1, 3, 7, 14, settings?.birthdayDaysBefore ?? 7])].sort((a, b) => a - b));

	const test = () =>
		run(async () => {
			const devices = await push.test();
			return devices > 0 ? tp('push.testSent', devices) : t('push.testNone');
		});

	const disable = () => run(async () => (await push.disable(), ''));
</script>

<section class="card">
	<h2>{t('push.title')}</h2>
	{#if push.state === 'on'}
		<p>{t('push.on')}</p>
		<div class="actions">
			<button class="button secondary small" onclick={test}>{t('push.test')}</button>
			<button class="button secondary small" onclick={disable}>{t('push.disable')}</button>
		</div>
	{:else}
		<PushPrompt />
	{/if}

	{#if settings}
		<label class="switch">
			<input type="checkbox" checked={settings.added} onchange={(e) => save({ added: e.currentTarget.checked })} />
			{t('push.added')}
		</label>
		<label class="switch">
			<input type="checkbox" checked={settings.changed} onchange={(e) => save({ changed: e.currentTarget.checked })} />
			{t('push.changed')}
		</label>
		<label class="switch">
			<input type="checkbox" checked={settings.todos} onchange={(e) => save({ todos: e.currentTarget.checked })} />
			{t('push.todos')}
		</label>
		<label class="switch">
			<input type="checkbox" checked={settings.birthdays} onchange={(e) => save({ birthdays: e.currentTarget.checked })} />
			{t('push.birthdays')}
		</label>
		{#if settings.birthdays}
			<label class="field">
				{t('push.birthdayDays')}
				<select value={settings.birthdayDaysBefore} onchange={(e) => save({ birthdayDaysBefore: Number(e.currentTarget.value) })}>
					{#each advance as days (days)}
						<option value={days}>{days === 0 ? t('push.birthdayDays.none') : tp('push.birthdayDays', days)}</option>
					{/each}
				</select>
			</label>
		{/if}
		{#if settings.birthdays || settings.todos}
			<label class="field">{t('push.morning')}<input type="time" bind:value={morning} onchange={saveMorning} /></label>
		{/if}
		<label class="switch">
			<input
				type="checkbox"
				checked={settings.quietFrom !== null}
				onchange={(e) => save(e.currentTarget.checked ? { quietFrom: from || '22:00', quietTo: to || '07:00' } : { quietFrom: null, quietTo: null })}
			/>
			{t('push.quiet')}
		</label>
		{#if settings.quietFrom !== null}
			<div class="hours">
				<label class="field">{t('push.quietFrom')}<input type="time" bind:value={from} onchange={saveHours} /></label>
				<label class="field">{t('push.quietTo')}<input type="time" bind:value={to} onchange={saveHours} /></label>
			</div>
			<p class="hint">{t('push.quietHint')}</p>
		{/if}
	{/if}
	{#if note}<p class="hint" role="status">{note}</p>{/if}
	{#if error}<p class="error" role="alert">{error}</p>{/if}
</section>

<style>
	section {
		display: grid;
		gap: 12px;
		padding: var(--space);
	}

	h2 {
		font-size: 16px;
	}

	p {
		margin: 0;
	}

	.switch {
		display: flex;
		align-items: center;
		gap: 10px;
		min-height: 40px;
	}

	.switch input {
		flex: none;
	}

	.hours {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 10px;
	}
</style>
