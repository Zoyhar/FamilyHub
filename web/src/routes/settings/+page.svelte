<script lang="ts">
	import { version } from '$app/env';
	import { i18n, LOCALES, setLocalePreference, t, type Locale } from '#lib/i18n/index.svelte.js';
	import { session } from '#lib/session.svelte.js';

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

	label {
		display: flex;
		align-items: center;
		gap: 10px;
		min-height: 40px;
	}

	input {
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
