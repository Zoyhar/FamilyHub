<script lang="ts">
	import { goto } from '$app/navigation';
	import { api, type Principal } from '#lib/api/client.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { ListKind } from '#lib/lists/apply.js';
	import { listSync } from '#lib/lists/sync.svelte.js';
	import { people } from '#lib/people.svelte.js';
	import { session } from '#lib/session.svelte.js';
	import AudiencePicker from '#lib/components/AudiencePicker.svelte';
	import Icon, { type IconName } from '#lib/components/Icon.svelte';

	const kinds: { kind: ListKind; icon: IconName }[] = [
		{ kind: 'shopping', icon: 'cart' },
		{ kind: 'todo', icon: 'lists' },
		{ kind: 'gift', icon: 'gift' }
	];

	let kind = $state<ListKind>('shopping');
	let title = $state('');
	let recipientId = $state('');
	let audience = $state<Principal[]>([]);
	let audienceTouched = false;
	// Until the default audience is known, a quick tap would create a private list by accident.
	let busy = $state(true);

	$effect(() => {
		people.load();
		// By default a new list is shared with all of the user's households.
		api
			.listHouseholds()
			.then((hh) => {
				if (!audienceTouched) audience = hh.map((h) => ({ type: 'household' as const, id: h.id }));
			})
			.catch(() => undefined) // offline: the user picks the audience by hand
			.finally(() => (busy = false));
	});

	async function create(event: SubmitEvent) {
		event.preventDefault();
		if (busy) return;
		busy = true;
		const id = crypto.randomUUID();
		await listSync.mutate({
			type: 'createList',
			targetId: id,
			kind,
			title: title.trim(),
			audience,
			...(kind === 'gift' && recipientId ? { recipientId } : {})
		});
		await goto(`/lists/${id}`, { replaceState: true });
	}
</script>

<a class="back" href="/lists">‹ {t('lists.title')}</a>
<h1 class="page-title">{t('lists.new')}</h1>

<form class="section" onsubmit={create}>
	<div class="kinds" role="radiogroup" aria-label={t('lists.title')}>
		{#each kinds as k (k.kind)}
			<label class="card kind" class:on={kind === k.kind}>
				<input type="radio" name="kind" value={k.kind} bind:group={kind} />
				<Icon name={k.icon} />
				<span>
					<strong>{t(`lists.kind.${k.kind}`)}</strong>
					<span class="hint">{t(`lists.kindHint.${k.kind}`)}</span>
				</span>
			</label>
		{/each}
	</div>

	<div class="card form">
		<label class="field">
			{t('lists.name')}
			<input bind:value={title} placeholder={t('lists.namePlaceholder')} maxlength="80" required />
		</label>
		{#if kind === 'gift' && people.guardedChildren.length > 0}
			<label class="field">
				{t('lists.recipient')}
				<select bind:value={recipientId}>
					<option value="">{session.me?.displayName ?? t('lists.me')}</option>
					{#each people.guardedChildren as child (child.id)}
						<option value={child.id}>{child.displayName}</option>
					{/each}
				</select>
			</label>
		{/if}
		<div class="field">
			{t('lists.sharedWith')}
			<div onchange={() => (audienceTouched = true)} role="presentation">
				<AudiencePicker bind:value={audience} />
			</div>
		</div>
		<div class="actions"><button class="button" type="submit" disabled={busy || !title.trim()}>{t('lists.create')}</button></div>
	</div>
</form>

<style>
	.kinds {
		display: grid;
		gap: 8px;
	}

	.kind {
		display: flex;
		align-items: center;
		gap: 12px;
		padding: 12px var(--space);
		cursor: pointer;
		color: var(--text-muted);
	}

	.kind.on {
		border-color: var(--accent);
		color: var(--accent);
		background: var(--accent-soft);
	}

	.kind > span {
		display: grid;
	}

	.kind strong {
		color: var(--text);
	}

	.kind input {
		position: absolute;
		opacity: 0;
		pointer-events: none;
	}

	.kind:has(input:focus-visible) {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}
</style>
