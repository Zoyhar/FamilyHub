<script lang="ts">
	import { goto } from '$app/navigation';
	import { api, type HouseholdSummary, type Invitation, type Person } from '#lib/api/client.js';
	import { formatDayMonth, nextBirthday } from '#lib/birthdays.js';
	import { messageFor } from '#lib/errors.js';
	import { i18n, t, tp, type MessageKey } from '#lib/i18n/index.svelte.js';
	import { session } from '#lib/session.svelte.js';
	import Icon, { type IconName } from '#lib/components/Icon.svelte';
	import InstallHint from '#lib/components/InstallHint.svelte';
	import PersonRow from '#lib/components/PersonRow.svelte';

	const modules: { href: string; icon: IconName; title: MessageKey; description: MessageKey; color: string }[] = [
		{ href: '/calendar', icon: 'calendar', title: 'nav.calendar', description: 'module.calendar.description', color: 'var(--calendar)' },
		{ href: '/lists', icon: 'lists', title: 'nav.lists', description: 'module.lists.description', color: 'var(--lists)' },
		{ href: '/members', icon: 'members', title: 'nav.members', description: 'module.members.description', color: 'var(--members)' }
	];

	// An installed app can stay open for days.
	let now = $state(new Date());
	$effect(() => {
		const refresh = () => document.visibilityState === 'visible' && (now = new Date());
		document.addEventListener('visibilitychange', refresh);
		return () => document.removeEventListener('visibilitychange', refresh);
	});
	const hour = $derived(now.getHours());
	const greetingKey = $derived<MessageKey>(
		hour >= 5 && hour < 12 ? 'greeting.morning' : hour >= 12 && hour < 18 ? 'greeting.afternoon' : 'greeting.evening'
	);

	const firstName = $derived(session.me?.displayName.split(' ')[0] ?? '');
	const today = $derived(
		new Intl.DateTimeFormat(i18n.locale, { weekday: 'long', day: 'numeric', month: 'long' }).format(now)
	);

	let invitations = $state<Invitation[]>([]);
	let households = $state<HouseholdSummary[] | null>(null);
	let people = $state<Person[]>([]);
	let error = $state('');
	let householdName = $state('');

	async function load() {
		const [inv, hh, pp] = await Promise.allSettled([api.myInvitations(), api.listHouseholds(), api.listPeople()]);
		if (inv.status === 'fulfilled') invitations = inv.value;
		if (hh.status === 'fulfilled') households = hh.value;
		if (pp.status === 'fulfilled') people = pp.value;
	}

	$effect(() => {
		if (session.me) load();
	});

	async function respond(inv: Invitation, accept: boolean) {
		error = '';
		try {
			if (accept) {
				await api.acceptInvitation(inv.id);
				await goto(`/members/households/${inv.household.id}`);
			} else {
				await api.declineInvitation(inv.id);
				await load();
			}
		} catch (e) {
			error = messageFor(e);
		}
	}

	let creating = $state(false);
	async function createHousehold(event: SubmitEvent) {
		event.preventDefault();
		if (creating) return;
		creating = true;
		error = '';
		try {
			const hh = await api.createHousehold(householdName);
			await goto(`/members/households/${hh.id}`);
		} catch (e) {
			error = messageFor(e);
		} finally {
			creating = false;
		}
	}

	const birthdays = $derived(
		people
			.flatMap((p) => {
				const next = p.birthdate ? nextBirthday(p.birthdate, now) : null;
				return next && next.inDays <= 30 ? [{ person: p, next }] : [];
			})
			.sort((a, b) => a.next.inDays - b.next.inDays)
			.slice(0, 3)
	);
</script>

<section class="hello">
	<p class="date">{today}</p>
	<h1>{firstName ? t(greetingKey, { name: firstName }) : t('greeting.anonymous')}</h1>
	<p class="tagline">{t('app.tagline')}</p>
</section>

{#if error}<p class="error" role="alert">{error}</p>{/if}

{#each invitations as inv (inv.id)}
	<aside class="card invite">
		<p>{t('invitations.banner', { name: inv.invitedBy.displayName, household: inv.household.name })}</p>
		<div class="actions">
			<button class="button" onclick={() => respond(inv, true)}>{t('invitations.accept')}</button>
			<button class="button secondary" onclick={() => respond(inv, false)}>{t('invitations.decline')}</button>
		</div>
	</aside>
{/each}

{#if households && households.length === 0 && invitations.length === 0}
	<form class="card onboarding" onsubmit={createHousehold}>
		<h2>{t('onboarding.title')}</h2>
		<p class="hint">{t('onboarding.text')}</p>
		<label class="field">
			<span class="visually-hidden">{t('members.newHousehold')}</span>
			<input bind:value={householdName} placeholder={t('household.namePlaceholder')} maxlength="60" required />
		</label>
		<div class="actions"><button class="button" type="submit">{t('common.create')}</button></div>
	</form>
{/if}

<InstallHint />

{#if birthdays.length > 0}
	<section class="section">
		<h2 class="section-title">{t('members.upcomingBirthdays')}</h2>
		<ul class="card list">
			{#each birthdays as b (b.person.id)}
				<li>
					<PersonRow
						id={b.person.id}
						name={b.person.displayName}
						subtitle="{formatDayMonth(b.next.date, i18n.locale)} · {tp('person.age', b.next.turns)}"
						href="/members/people/{b.person.id}"
					>
						{#snippet trailing()}
							<span class="badge" class:accent={b.next.inDays <= 7}>
								{b.next.inDays === 0 ? t('members.birthdayToday') : tp('members.birthdayIn', b.next.inDays)}
							</span>
						{/snippet}
					</PersonRow>
				</li>
			{/each}
		</ul>
	</section>
{/if}

<section class="modules">
	{#each modules as module (module.href)}
		<a class="card module" href={module.href} style:--module-color={module.color}>
			<span class="icon"><Icon name={module.icon} /></span>
			<span class="text">
				<strong>{t(module.title)}</strong>
				<span>{t(module.description)}</span>
			</span>
			<Icon name="chevron" size={20} />
		</a>
	{/each}
</section>

<style>
	.hello {
		padding: 8px 0 4px;
	}

	.date {
		margin: 0 0 4px;
		color: var(--text-muted);
		font-size: 14px;
	}

	.date::first-letter {
		text-transform: uppercase;
	}

	h1 {
		font-size: 28px;
		letter-spacing: -0.02em;
	}

	.tagline {
		margin: 6px 0 0;
		color: var(--text-muted);
	}

	.invite,
	.onboarding {
		display: grid;
		gap: 10px;
		padding: var(--space);
	}

	.invite {
		border-color: var(--accent);
		background: var(--accent-soft);
	}

	.invite p,
	.onboarding h2 {
		margin: 0;
		font-weight: 600;
	}

	.onboarding h2 {
		font-size: 18px;
	}

	.modules {
		display: grid;
		gap: 12px;
	}

	.module {
		display: flex;
		align-items: center;
		gap: 14px;
		padding: 14px var(--space);
		text-decoration: none;
		color: var(--text-muted);
	}

	.icon {
		display: grid;
		place-items: center;
		flex: none;
		width: 44px;
		height: 44px;
		border-radius: 12px;
		color: var(--module-color);
		background: color-mix(in srgb, var(--module-color) 14%, transparent);
	}

	.text {
		flex: 1;
		display: grid;
		gap: 2px;
		font-size: 14px;
	}

	.text strong {
		color: var(--text);
		font-size: 16px;
	}
</style>
