<script lang="ts" module>
	const palette = ['#c4553a', '#3f7d6e', '#5c6bb0', '#b07a2a', '#8a4f9e', '#2f7fa3', '#a14d6b', '#5a8a3a'];

	export function colorFor(id: string): string {
		let hash = 0;
		for (const ch of id) hash = (hash * 31 + ch.charCodeAt(0)) >>> 0;
		return palette[hash % palette.length];
	}

	function initials(name: string): string {
		const parts = name.trim().split(/\s+/).filter(Boolean);
		const letters = parts.length > 1 ? parts[0][0] + parts[parts.length - 1][0] : (parts[0] ?? '?').slice(0, 2);
		return letters.toUpperCase();
	}
</script>

<script lang="ts">
	let { id, name, size = 40 }: { id: string; name: string; size?: number } = $props();
</script>

<span
	class="avatar"
	aria-hidden="true"
	style:--avatar-color={colorFor(id)}
	style:width="{size}px"
	style:height="{size}px"
	style:font-size="{Math.round(size * 0.38)}px"
>
	{initials(name)}
</span>

<style>
	.avatar {
		display: inline-grid;
		place-items: center;
		flex: none;
		border-radius: 50%;
		font-weight: 650;
		color: var(--avatar-color);
		background: color-mix(in srgb, var(--avatar-color) 16%, transparent);
		letter-spacing: 0.02em;
	}
</style>
