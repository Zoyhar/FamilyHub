<script lang="ts">
	import { api, ApiError, OfflineError, type Place, type PlaceSuggestion } from '#lib/api/client.js';
	import { i18n, t } from '#lib/i18n/index.svelte.js';

	const DEBOUNCE_MS = 300;
	const MIN_CHARS = 3;

	let { location = $bindable(), place = $bindable() }: { location: string; place: Place | null } = $props();

	const listId = `places-${crypto.randomUUID()}`;
	let suggestions = $state<PlaceSuggestion[]>([]);
	let provider = $state<'google' | 'osm' | 'none'>('none');
	let active = $state(-1);
	let problem = $state('');
	let open = $state(false);
	let disabled = false;
	let session = crypto.randomUUID();
	let latest = 0;
	let timer: ReturnType<typeof setTimeout> | undefined;
	let blurTimer: ReturnType<typeof setTimeout> | undefined;

	$effect(() => () => {
		clearTimeout(timer);
		clearTimeout(blurTimer);
	});

	function oninput() {
		place = null;
		problem = '';
		clearTimeout(timer);
		const q = location.trim();
		if (disabled || q.length < MIN_CHARS || !navigator.onLine) {
			close();
			return;
		}
		timer = setTimeout(() => void search(q), DEBOUNCE_MS);
	}

	async function search(q: string) {
		const ticket = ++latest;
		try {
			const res = await api.suggestPlaces(q, session, i18n.locale);
			if (ticket !== latest) return;
			if (res.provider === 'none') disabled = true;
			provider = res.provider;
			suggestions = res.suggestions;
			active = -1;
			open = suggestions.length > 0;
		} catch (error) {
			if (ticket !== latest) return;
			close();
			// Typing on keeps working: the text is saved as it is.
			if (error instanceof ApiError && error.status === 503) disabled = true;
			if (!(error instanceof OfflineError)) problem = t('calendar.place.unavailable');
		}
	}

	async function pick(s: PlaceSuggestion) {
		close();
		location = s.label;
		const used = session;
		session = crypto.randomUUID();
		if (s.place) {
			place = s.place;
			return;
		}
		try {
			const found = await api.placeDetails(s.id, used, i18n.locale);
			if (location === s.label) place = found;
		} catch {
			problem = t('calendar.place.unavailable');
		}
	}

	function close() {
		latest++;
		open = false;
		suggestions = [];
		active = -1;
	}

	function onkeydown(e: KeyboardEvent) {
		if (!open) return;
		if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
			e.preventDefault();
			const n = suggestions.length;
			active = e.key === 'ArrowDown' ? (active + 1) % n : active <= 0 ? n - 1 : active - 1;
		} else if (e.key === 'Enter' && active >= 0) {
			e.preventDefault();
			void pick(suggestions[active]);
		} else if (e.key === 'Escape') {
			e.preventDefault();
			close();
		}
	}
</script>

<div class="field place">
	<label for="{listId}-input">{t('calendar.event.location')}</label>
	<input
		id="{listId}-input"
		bind:value={location}
		{oninput}
		{onkeydown}
		onblur={() => (blurTimer = setTimeout(close, 150))}
		maxlength="300"
		autocomplete="off"
		role="combobox"
		aria-autocomplete="list"
		aria-expanded={open}
		aria-controls={listId}
		aria-activedescendant={active >= 0 ? `${listId}-${active}` : undefined}
	/>
	{#if place}
		<p class="hint">{place.address}</p>
	{/if}
	{#if problem}
		<p class="hint">{problem}</p>
	{/if}
	{#if open}
		<div class="popup">
			<ul id={listId} role="listbox" aria-label={t('calendar.place.suggestions')}>
				{#each suggestions as s, i (s.id)}
					<li id="{listId}-{i}" role="option" aria-selected={i === active}>
						<button type="button" tabindex="-1" onpointerdown={(e) => e.preventDefault()} onclick={() => pick(s)}>
							<span class="label">{s.label}</span>
							{#if s.secondary}<span class="secondary">{s.secondary}</span>{/if}
						</button>
					</li>
				{/each}
			</ul>
			<p class="attribution">{provider === 'google' ? t('calendar.place.byGoogle') : t('calendar.place.byOsm')}</p>
		</div>
	{/if}
</div>

<style>
	.place {
		position: relative;
	}

	.popup {
		position: absolute;
		top: calc(100% + 4px);
		left: 0;
		right: 0;
		z-index: 10;
		border: 1px solid var(--border);
		border-radius: var(--radius-small);
		background: var(--surface);
		box-shadow: 0 6px 20px rgb(0 0 0 / 18%);
		overflow: hidden;
	}

	ul {
		margin: 0;
		padding: 0;
		list-style: none;
	}

	li + li {
		border-top: 1px solid var(--border);
	}

	li button {
		display: grid;
		gap: 2px;
		width: 100%;
		min-height: 48px;
		padding: 8px 12px;
		border: 0;
		background: transparent;
		color: var(--text);
		font: inherit;
		text-align: left;
	}

	li[aria-selected='true'] button,
	li button:hover {
		background: var(--hover, rgb(0 0 0 / 6%));
	}

	.label {
		font-weight: 600;
	}

	.secondary {
		font-size: 13px;
		color: var(--text-muted);
	}

	.attribution {
		margin: 0;
		padding: 4px 12px;
		font-size: 12px;
		color: var(--text-muted);
		text-align: right;
	}
</style>
