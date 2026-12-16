<script lang="ts">
	import type { Snippet } from 'svelte';
	import Avatar from './Avatar.svelte';

	let {
		id,
		name,
		suffix = '',
		subtitle = '',
		href,
		trailing
	}: { id: string; name: string; suffix?: string; subtitle?: string; href?: string; trailing?: Snippet } = $props();
</script>

<div class="row">
	<svelte:element this={href ? 'a' : 'span'} class="main" {href}>
		<Avatar {id} {name} />
		<span class="text">
			<span class="name">{name}{#if suffix}<span class="suffix">&nbsp;({suffix})</span>{/if}</span>
			{#if subtitle}<span class="subtitle">{subtitle}</span>{/if}
		</span>
	</svelte:element>
	{#if trailing}<span class="trailing">{@render trailing()}</span>{/if}
</div>

<style>
	.row {
		display: flex;
		align-items: center;
		gap: 8px;
		padding-right: var(--space);
	}

	.main {
		flex: 1;
		min-width: 0;
		display: flex;
		align-items: center;
		gap: 12px;
		padding: 10px 0 10px var(--space);
		min-height: 60px;
		color: inherit;
		text-decoration: none;
	}

	.text {
		flex: 1;
		min-width: 0;
		display: grid;
	}

	.name {
		font-weight: 550;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.suffix {
		color: var(--text-muted);
		font-weight: 400;
	}

	.subtitle {
		color: var(--text-muted);
		font-size: 13px;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.trailing {
		display: flex;
		align-items: center;
		gap: 6px;
	}
</style>
