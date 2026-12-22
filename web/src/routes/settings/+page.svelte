<script lang="ts">
	import { version } from '$app/env';
	import { i18n, LOCALES, setLocalePreference, t, type Locale } from '#lib/i18n/index.svelte.js';
	import { session } from '#lib/session.svelte.js';
	import { api, type Principal } from '#lib/api/client.js';
	import { messageFor } from '#lib/errors.js';
	import NotificationSettings from '#lib/components/NotificationSettings.svelte';
	import AudiencePicker from '#lib/components/AudiencePicker.svelte';
	import { today } from '#lib/calendar/time.js';
	import { ACCENTS, applyAppearance, SWATCHES, THEMES, type Accent, type Theme } from '#lib/appearance.js';

	let profileName = $state('');
	let profileBirthdate = $state('');
	let profileAudience = $state<Principal[]>([]);
	let profileLoadedFor = $state('');
	let audienceKnown = false;
	let profileSaved = $state(false);
	let profileError = $state('');

	$effect(() => {
		const me = session.me;
		if (me && profileLoadedFor !== me.id) {
			profileName = me.displayName;
			profileBirthdate = me.birthdate ?? '';
			profileAudience = [...me.birthdateAudience];
			profileLoadedFor = me.id;
			// A first birthdate is shared with one's households unless chosen otherwise: show it before saving.
			if (!me.birthdate && profileAudience.length === 0) {
				api
					.listHouseholds()
					.then((hh) => {
						if (profileAudience.length === 0) profileAudience = hh.map((h) => ({ type: 'household' as const, id: h.id }));
						audienceKnown = true;
					})
					.catch(() => undefined);
			} else {
				audienceKnown = true;
			}
		}
	});

	async function saveProfile(event: SubmitEvent) {
		event.preventDefault();
		profileSaved = false;
		profileError = '';
		try {
			await session.update({
				displayName: profileName,
				birthdate: profileBirthdate || null,
				...(audienceKnown && profileBirthdate ? { birthdateAudience: profileAudience } : {})
			});
			profileAudience = [...(session.me?.birthdateAudience ?? [])];
			profileSaved = true;
		} catch (e) {
			profileError = messageFor(e);
		}
	}

	let saved = $state(false);
	let failed = $state(false);

	let appearanceSaved = $state(false);
	let appearanceFailed = $state(false);

	// Applied at once; the profile keeps it for the other devices.
	async function chooseAppearance(change: { theme?: Theme; accent?: Accent }) {
		const me = session.me;
		if (!me) return;
		applyAppearance(change.theme ?? me.theme, change.accent ?? me.accent);
		appearanceSaved = false;
		appearanceFailed = false;
		try {
			await session.update(change);
			appearanceSaved = true;
		} catch {
			applyAppearance(me.theme, me.accent);
			appearanceFailed = true;
		}
	}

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
			<input type="date" bind:value={profileBirthdate} min="1900-01-01" max={today()} />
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

{#if session.me}
	<section class="card">
		<h2>{t('appearance.title')}</h2>
		<div class="options" role="radiogroup" aria-label={t('appearance.theme')}>
			{#each THEMES as theme (theme)}
				<label>
					<input type="radio" name="theme" checked={session.me.theme === theme} onchange={() => chooseAppearance({ theme })} />
					{t(`appearance.theme.${theme}`)}
				</label>
			{/each}
		</div>
		<p class="label">{t('appearance.accent')}</p>
		<div class="swatches" role="radiogroup" aria-label={t('appearance.accent')}>
			{#each ACCENTS as accent (accent)}
				<label class="swatch" style:--swatch={SWATCHES[accent]} title={t(`appearance.accent.${accent}`)}>
					<input
						type="radio"
						name="accent"
						checked={session.me.accent === accent}
						aria-label={t(`appearance.accent.${accent}`)}
						onchange={() => chooseAppearance({ accent })}
					/>
				</label>
			{/each}
		</div>
		{#if appearanceSaved}<p class="note" role="status">{t('settings.saved')}</p>{/if}
		{#if appearanceFailed}<p class="note" role="status">{t('status.error')}</p>{/if}
	</section>
{/if}

{#if session.me}<NotificationSettings />{/if}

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

	.label {
		margin: 12px 0 8px;
		font-weight: 600;
	}

	.swatches {
		display: flex;
		flex-wrap: wrap;
		gap: 12px;
	}

	.swatch {
		width: 36px;
		height: 36px;
		border-radius: 50%;
		background: var(--swatch);
		cursor: pointer;
	}

	.swatch:has(input:checked) {
		box-shadow:
			0 0 0 3px var(--surface),
			0 0 0 5px var(--swatch);
	}

	.swatch:has(input:focus-visible) {
		outline: 2px solid var(--text);
		outline-offset: 5px;
	}

	.swatch input {
		width: 100%;
		height: 100%;
		margin: 0;
		opacity: 0;
		cursor: pointer;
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
