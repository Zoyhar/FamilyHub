<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, type Household, type Member, type PersonSummary, type RemovalPreview, type Role } from '#lib/api/client.js';
	import { messageFor } from '#lib/errors.js';
	import { i18n, t, tp } from '#lib/i18n/index.svelte.js';
	import { session } from '#lib/session.svelte.js';
	import Icon from '#lib/components/Icon.svelte';
	import PersonRow from '#lib/components/PersonRow.svelte';
	import ShareMessage from '#lib/components/ShareMessage.svelte';
	import { today } from '#lib/calendar/time.js';
	import { shareOrCopy } from '#lib/share.js';

	const id = $derived(page.params.id ?? '');
	let hh = $state<Household | null>(null);
	let error = $state('');
	let actionError = $state('');
	let openMember = $state<string | null>(null);

	let renaming = $state(false);
	let newName = $state('');

	let inviteEmail = $state('');
	let inviteRole = $state<Role>('member');
	let createdFor = $state('');

	let childName = $state('');
	let childBirthdate = $state('');
	let addingChild = $state(false);

	const isAdmin = $derived(hh?.myRole === 'admin');

	async function load() {
		try {
			hh = await api.getHousehold(id);
			error = '';
		} catch (e) {
			error = messageFor(e);
		}
	}

	$effect(() => {
		if (id) load();
	});

	let busy = false;
	/** One action at a time: a double tap must not add two children. */
	async function run(action: () => Promise<unknown>) {
		if (busy) return false;
		busy = true;
		actionError = '';
		try {
			await action();
			await load();
			return true;
		} catch (e) {
			actionError = messageFor(e);
			return false;
		} finally {
			busy = false;
		}
	}

	async function rename(event: SubmitEvent) {
		event.preventDefault();
		if (await run(() => api.renameHousehold(id, newName))) renaming = false;
	}

	function setRole(m: Member, role: Role) {
		openMember = null;
		run(() => api.setMemberRole(id, m.person.id, role));
	}

	const names = (people: PersonSummary[]) =>
		new Intl.ListFormat(i18n.locale, { type: 'conjunction' }).format(people.map((p) => p.displayName));

	/** Asks before someone leaves, saying what that changes; false when they can't or it was declined. */
	async function confirmRemoval(who: { id: string; name: string }, question: string): Promise<boolean> {
		actionError = '';
		const self = who.id === session.me?.id;
		let r: RemovalPreview;
		try {
			r = await api.previewRemoval(id, who.id);
		} catch (e) {
			actionError = messageFor(e);
			return false;
		}
		if (r.withoutGuardian.length > 0) {
			actionError = t('household.withoutGuardian', { children: names(r.withoutGuardian) });
			return false;
		}
		const lines = [question];
		if (r.lostChildren.length > 0) {
			const children = names(r.lostChildren);
			lines.push(self ? t('household.youLoseChildren', { children }) : t('household.losesChildren', { name: who.name, children }));
		}
		if (r.lostGuardians.length > 0) lines.push(t('household.losesGuardians', { name: who.name, guardians: names(r.lostGuardians) }));
		if (r.deletesProfile) lines.push(t('household.deletesProfile', { name: who.name }));
		if (r.handedOver > 0) lines.push(self ? tp('household.youHandOver', r.handedOver) : tp('household.handsOver', r.handedOver, { name: who.name }));
		return confirm(lines.join('\n\n'));
	}

	async function remove(m: Member) {
		if (!hh) return;
		const { id: userId, displayName: name } = m.person;
		if (!(await confirmRemoval({ id: userId, name }, t('household.confirmRemove', { name, household: hh.name })))) return;
		openMember = null;
		run(() => api.removeMember(id, userId));
	}

	async function leave() {
		if (!hh || !session.me) return;
		if (!(await confirmRemoval({ id: session.me.id, name: session.me.displayName }, t('household.confirmLeave', { household: hh.name })))) return;
		try {
			await api.removeMember(id, session.me.id);
			await goto('/members');
		} catch (e) {
			actionError = messageFor(e);
		}
	}

	async function invite(event: SubmitEvent) {
		event.preventDefault();
		const email = inviteEmail.trim();
		if (await run(() => api.invite(id, email, inviteRole))) {
			createdFor = email;
			inviteEmail = '';
		}
	}

	const inviteMessage = $derived(t('household.inviteMessage', { household: hh?.name ?? '', url: location.origin }));

	async function addChild(event: SubmitEvent) {
		event.preventDefault();
		if (await run(() => api.createChild(id, childName, childBirthdate || null))) {
			childName = '';
			childBirthdate = '';
			addingChild = false;
		}
	}
</script>

<a class="back" href="/members">‹ {t('members.title')}</a>

{#if error}<p class="error">{error}</p>{/if}

{#if hh}
	{#if renaming}
		<form class="card form" onsubmit={rename}>
			<label class="field">
				{t('household.rename')}
				<input bind:value={newName} maxlength="60" required />
			</label>
			<div class="actions">
				<button class="button" type="submit">{t('common.save')}</button>
				<button class="button secondary" type="button" onclick={() => (renaming = false)}>{t('common.cancel')}</button>
			</div>
		</form>
	{:else}
		<div class="title-row">
			<h1 class="page-title">{hh.name}</h1>
			{#if isAdmin}
				<button class="button secondary small" onclick={() => ((newName = hh?.name ?? ''), (renaming = true))}>
					{t('household.rename')}
				</button>
			{/if}
		</div>
	{/if}

	{#if actionError}<p class="error" role="alert">{actionError}</p>{/if}

	<section class="section">
		<ul class="card list">
			{#each hh.members as m (m.person.id)}
				<li>
					<PersonRow
						id={m.person.id}
						name={m.person.displayName}
						suffix={m.person.id === session.me?.id ? t('common.you') : ''}
						subtitle={m.person.kind === 'managed' ? t('kind.managed') : ''}
						href={m.person.id === session.me?.id ? '/settings' : `/members/people/${m.person.id}`}
					>
						{#snippet trailing()}
							{#if m.role === 'admin'}<span class="badge accent">{t('role.admin')}</span>{/if}
							{#if isAdmin && m.person.id !== session.me?.id}
								<button
									class="more"
									aria-label="{m.person.displayName}: actions"
									aria-expanded={openMember === m.person.id}
									onclick={() => (openMember = openMember === m.person.id ? null : m.person.id)}>⋯</button
								>
							{/if}
						{/snippet}
					</PersonRow>
					{#if openMember === m.person.id}
						<div class="member-actions">
							{#if m.person.kind === 'full'}
								{#if m.role === 'admin'}
									<button class="button secondary small" onclick={() => setRole(m, 'member')}>{t('household.makeMember')}</button>
								{:else}
									<button class="button secondary small" onclick={() => setRole(m, 'admin')}>{t('household.makeAdmin')}</button>
								{/if}
							{/if}
							<button class="button danger small" onclick={() => remove(m)}>{t('household.remove')}</button>
						</div>
					{/if}
				</li>
			{/each}
		</ul>
	</section>

	{#if isAdmin}
		{#if hh.invitations.length > 0}
			<section class="section">
				<h2 class="section-title">{t('household.pending')}</h2>
				<ul class="card list">
					{#each hh.invitations as inv (inv.id)}
						<li class="pending">
							<span>
								<strong>{inv.email}</strong>
								<span class="hint">
									{inv.targetUser ? inv.targetUser.displayName : t(`role.${inv.role}`)}
								</span>
							</span>
							<button
								class="icon-button"
								aria-label={t('household.shareInvite', { email: inv.email })}
								onclick={() => shareOrCopy(inviteMessage, 'FamilyHub')}
							>
								<Icon name="share" size={20} />
							</button>
							<button
								class="button danger small"
								aria-label="{t('household.revoke')}: {inv.email}"
								onclick={() => run(() => api.revokeInvitation(inv.id))}>{t('common.cancel')}</button
							>
						</li>
					{/each}
				</ul>
			</section>
		{/if}

		<section class="section">
			<h2 class="section-title">{t('household.invite')}</h2>
			<form class="card form" onsubmit={invite}>
				<label class="field">
					{t('household.inviteEmail')}
					<input type="email" bind:value={inviteEmail} autocomplete="off" required />
				</label>
				<label class="field">
					{t('household.inviteRole')}
					<select bind:value={inviteRole}>
						<option value="member">{t('role.member')}</option>
						<option value="admin">{t('role.admin')}</option>
					</select>
				</label>
				<div class="actions"><button class="button" type="submit">{t('household.inviteSend')}</button></div>
				{#if createdFor}
					<ShareMessage intro={t('household.inviteCreated', { email: createdFor })} message={inviteMessage} />
				{/if}
			</form>
		</section>

		<section class="section">
			<h2 class="section-title">
				{t('household.addChild')}
				{#if !addingChild}<button class="link" onclick={() => (addingChild = true)}>+</button>{/if}
			</h2>
			{#if addingChild}
				<form class="card form" onsubmit={addChild}>
					<p class="hint">{t('household.addChildHint')}</p>
					<label class="field">
						{t('household.childName')}
						<input bind:value={childName} maxlength="80" required />
					</label>
					<label class="field">
						{t('profile.birthdate')}
						<input type="date" bind:value={childBirthdate} min="1900-01-01" max={today()} />
					</label>
					<div class="actions">
						<button class="button" type="submit">{t('common.create')}</button>
						<button class="button secondary" type="button" onclick={() => (addingChild = false)}>{t('common.cancel')}</button>
					</div>
				</form>
			{:else}
				<p class="hint">{t('household.addChildHint')}</p>
			{/if}
		</section>
	{/if}

	<div class="actions leave"><button class="button danger" onclick={leave}>{t('household.leave')}</button></div>
{/if}

<style>
	.title-row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
	}

	.more {
		width: 36px;
		height: 36px;
		border-radius: 50%;
		border: 0;
		background: transparent;
		color: var(--text-muted);
		font-size: 20px;
		line-height: 1;
	}

	.member-actions {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
		padding: 0 var(--space) 12px 68px;
	}

	.pending {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
		padding: 12px var(--space);
	}

	.pending > span {
		flex: 1;
		display: grid;
		min-width: 0;
	}

	.pending strong {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.icon-button {
		display: grid;
		place-items: center;
		width: 36px;
		height: 36px;
		border: 0;
		border-radius: 50%;
		background: transparent;
		color: var(--accent);
	}

	.leave {
		justify-content: center;
		padding: 8px 0;
	}
</style>
