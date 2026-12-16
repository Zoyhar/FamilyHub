<script lang="ts">
	import { version } from '$app/env';
	import { i18n, LOCALES, setLocalePreference, t, type Locale } from '#lib/i18n/index.svelte.js';
	import { session } from '#lib/session.svelte.js';
	import type { Principal } from '#lib/api/client.js';
	import { messageFor } from '#lib/errors.js';
	import AudiencePicker from '#lib/components/AudiencePicker.svelte';

	let profileName = $state('');
	let profileBirthdate = $state('');
	let profileAudience = $state<Principal[]>([]);
	let profileLoadedFor = $state('');
	let profileSaved = $state(false);
	let profileError = $state('');

	$effect(() => {
		const me = session.me;
		if (me && profileLoadedFor !== me.id) {
			profileName = me.displayName;
			profileBirthdate = me.birthdate ?? '';
			profileAudience = [...me.birthdateAudience];
			profileLoadedFor = me.id;
		}
	});

	async function saveProfile(event: SubmitEvent) {
		event.preventDefault();
		profileSaved = false;
		profileError = '';
		try {
			const firstBirthdate = !session.me?.birthdate && profileAudience.length === 0;
			await session.update({
				displayName: profileName,
				birthdate: profileBirthdate || null,
				// Left out on a first birthdate so the server applies its default (your households).
				...(firstBirthdate ? {} : { birthdateAudience: profileAudience })
			});
			profileAudience = [...(session.me?.birthdateAudience ?? [])];
			profileSaved = true;
		} catch (e) {
			profileError = messageFor(e);
		}
	}

	let saved = $state(false);
	let failed = $state(false);

	async function choose(preference: Locale | null) {
		setLocalePreference(preference);
		saved = false;
		failed = false;
		try {
			await session.update({ locale: preference });
			saved = true;
		} catch {
			// The local choice still applies; it syncs the next time it is changed online.
			failed = true;
		}
	}
</script>

<h1>{t('settings.title')}</h1>

{#if session.me}
	<form class="card" onsubmit={saveProfile}>
		<h2>{t('profile.title')}</h2>
		<label class="field">
			{t('profile.displayName')}
			<input bind:value={profileName} maxlength="80" required />
		</label>
		<label class="field">
			{t('profile.birthdate')}
			<input type="date" bind:value={profileBirthdate} />
		</label>
		{#if profileBirthdate}
			<div class="field">
				{t('profile.birthdateVisibility')}
				<AudiencePicker bind:value={profileAudience} />
			</div>
		{/if}
		<div class="actions"><button class="button" type="submit">{t('common.save')}</button></div>
		{#if profileSaved}<p class="note" role="status">{t('settings.saved')}</p>{/if}
		{#if profileError}<p class="error" role="alert">{profileError}</p>{/if}
	</form>
{/if}

<section class="card">
	<h2>{t('settings.language')}</h2>
	<div class="options" role="radiogroup" aria-label={t('settings.language')}>
		<label>
			<input
				type="radio"
				name="locale"
				checked={i18n.preference === null}
				onchange={() => choose(null)}
			/>
			{t('settings.language.device')}
		</label>
		{#each LOCALES as locale (locale)}
			<label>
				<input
					type="radio"
					name="locale"
					checked={i18n.preference === locale}
					onchange={() => choose(locale)}
				/>
				{t(`locale.${locale}`)}
			</label>
		{/each}
	</div>
	{#if saved}<p class="note" role="status">{t('settings.saved')}</p>{/if}
	{#if failed}<p class="note" role="status">{t('status.error')}</p>{/if}
</section>

{#if session.me}
	<section class="card">
		<h2>{t('settings.account')}</h2>
		<p>{t('settings.signedInAs', { email: session.me.email })}</p>
	</section>
{/if}

<p class="version">{t('settings.version', { version })}</p>

<style>
	form {
		padding: var(--space);
		display: grid;
		gap: 12px;
	}

	h1 {
		font-size: 24px;
	}

	section {
		padding: var(--space);
		display: grid;
		gap: 12px;
	}

	h2 {
		font-size: 15px;
		color: var(--text-muted);
		font-weight: 600;
	}

	.options {
		display: grid;
		gap: 4px;
	}

	.options label {
		display: flex;
		align-items: center;
		gap: 10px;
		min-height: 40px;
	}

	input[type='radio'] {
		accent-color: var(--accent);
		width: 18px;
		height: 18px;
	}

	p {
		margin: 0;
	}

	.note,
	.version {
		color: var(--text-muted);
		font-size: 13px;
	}

	.version {
		text-align: center;
	}
</style>
