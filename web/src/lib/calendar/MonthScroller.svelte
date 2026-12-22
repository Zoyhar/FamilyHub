<script lang="ts">
	import { onMount, tick, untrack } from 'svelte';
	import { dayHeading, monthTitle, weekdayName } from './format.js';
	import { addDays, formatWall, parseWall, today, weekday } from './time.js';

	interface Month {
		y: number;
		m: number;
	}

	let {
		selected,
		visible = $bindable(),
		range = $bindable(),
		dots,
		onselect
	}: {
		selected: string;
		/** The month at the top of the scroller, for the title above it. */
		visible: Month;
		/** First day and number of days rendered, so the page expands events for them only. */
		range: { from: string; days: number };
		dots: (day: string) => string[];
		onselect: (day: string) => void;
	} = $props();

	const STEP = 12; // months added when the scroll nears either end; rare, as iOS stops a flick when it happens
	const EDGE = 800; // px from an end that triggers it
	const KEEP = 48; // months kept rendered; the far end is dropped beyond that

	const keyOf = (mo: Month) => `${mo.y}-${String(mo.m).padStart(2, '0')}`;
	const shift = (mo: Month, n: number): Month => {
		const d = new Date(mo.y, mo.m - 1 + n, 1);
		return { y: d.getFullYear(), m: d.getMonth() + 1 };
	};
	const firstDay = (mo: Month) => formatWall({ ...mo, d: 1, h: 0, min: 0 }, true);
	const daysIn = (mo: Month) => new Date(mo.y, mo.m, 0).getDate();

	// Where the scroller opens; later selections don't move it.
	const start = untrack(() => parseWall(selected));
	let months = $state<Month[]>(Array.from({ length: 19 }, (_, i) => shift(start, i - 6)));
	let scroller = $state<HTMLDivElement>();
	let busy = false;

	$effect(() => {
		const first = months[0];
		const last = months[months.length - 1];
		const from = firstDay(first);
		const days = Math.round((Date.UTC(last.y, last.m, 1) - Date.UTC(first.y, first.m - 1, 1)) / 86_400_000);
		range = { from, days };
	});

	function section(mo: Month): HTMLElement | null {
		return scroller?.querySelector<HTMLElement>(`[data-month="${keyOf(mo)}"]`) ?? null;
	}

	/** Scrolls so the month starts at the top; adds months first if it isn't rendered. */
	export async function scrollToMonth(mo: Month, smooth = true): Promise<void> {
		const first = months[0];
		const last = months[months.length - 1];
		if (mo.y * 12 + mo.m < first.y * 12 + first.m || mo.y * 12 + mo.m > last.y * 12 + last.m) {
			months = Array.from({ length: 19 }, (_, i) => shift(mo, i - 6));
			await tick();
			smooth = false;
		}
		const el = section(mo);
		if (!el || !scroller) return;
		// Animating across years is slow and dizzying: only nearby months glide into view.
		if (Math.abs(mo.y * 12 + mo.m - (visible.y * 12 + visible.m)) > 2) smooth = false;
		// Adding or dropping months mid-way would shift the target: hold that until the scroll ends.
		busy = true;
		const release = () => {
			clearTimeout(timer);
			busy = false;
			void onScroll();
		};
		const timer = setTimeout(release, 1000);
		scroller.addEventListener('scrollend', release, { once: true });
		scroller.scrollTo({ top: el.offsetTop, behavior: smooth ? 'smooth' : 'instant' });
		if (!smooth) release();
	}

	export function step(n: number): void {
		void scrollToMonth(shift(visible, n));
	}

	async function onScroll() {
		if (!scroller) return;
		const top = scroller.scrollTop;
		// The visible month is the one crossing a line just below the top edge.
		for (const el of scroller.querySelectorAll<HTMLElement>('[data-month]')) {
			if (el.offsetTop + el.offsetHeight > top + 24) {
				const [y, m] = el.dataset.month!.split('-').map(Number);
				if (y !== visible.y || m !== visible.m) visible = { y, m };
				break;
			}
		}
		const grow = top < EDGE ? -1 : top + scroller.clientHeight > scroller.scrollHeight - EDGE ? 1 : 0;
		if (!grow || busy) return;
		// Months added above, or dropped above, would move the content: keep the visible month in place.
		busy = true;
		const anchor = section(visible);
		const before = anchor ? anchor.offsetTop : 0;
		months =
			grow < 0
				? [...Array.from({ length: STEP }, (_, i) => shift(months[0], i - STEP)), ...months].slice(0, KEEP)
				: [...months, ...Array.from({ length: STEP }, (_, i) => shift(months[months.length - 1], i + 1))].slice(-KEEP);
		await tick();
		if (anchor?.isConnected) scroller.scrollTop += anchor.offsetTop - before;
		busy = false;
	}

	onMount(() => {
		void scrollToMonth(start, false);
		visible = { y: start.y, m: start.m };
	});
</script>

<div class="weekdays" aria-hidden="true">
	{#each Array.from({ length: 7 }, (_, i) => i) as i (i)}
		<span title={weekdayName(i)}>{weekdayName(i, 'narrow')}</span>
	{/each}
</div>
<div class="scroller" bind:this={scroller} onscroll={onScroll}>
	{#each months as mo (keyOf(mo))}
		{@const first = firstDay(mo)}
		<section class="month" data-month={keyOf(mo)} aria-label={monthTitle(mo.y, mo.m)}>
			<h3>{monthTitle(mo.y, mo.m)}</h3>
			<div class="days">
				{#each Array.from({ length: daysIn(mo) }, (_, i) => addDays(first, i)) as day, i (day)}
					<button
						class="cell"
						class:today={day === today()}
						style:grid-column-start={i === 0 ? weekday(first) + 1 : undefined}
						aria-pressed={day === selected}
						aria-label={dayHeading(day)}
						onclick={() => onselect(day)}
					>
						<span class="num">{i + 1}</span>
						<span class="dots">
							{#each dots(day) as color (color)}<span style:background={color}></span>{/each}
						</span>
					</button>
				{/each}
			</div>
		</section>
	{/each}
</div>

<style>
	.weekdays,
	.days {
		display: grid;
		grid-template-columns: repeat(7, 1fr);
		gap: 2px;
	}

	.weekdays span {
		text-align: center;
		color: var(--text-muted);
		font-size: 12px;
		text-transform: uppercase;
	}

	.scroller {
		/* Positioned, so the months' offsetTop is measured from the scroller itself. */
		position: relative;
		height: min(52dvh, 440px);
		overflow-y: auto;
		overscroll-behavior: contain;
		scroll-snap-type: y proximity;
		border-radius: var(--radius-small);
	}

	.month {
		scroll-snap-align: start;
		padding-bottom: 12px;
	}

	h3 {
		margin: 8px 0 6px;
		font-size: 15px;
		font-weight: 600;
	}

	h3::first-letter {
		text-transform: uppercase;
	}

	/* Two equal halves: the number above, the dots below. */
	.cell {
		display: grid;
		grid-template-rows: 1fr 1fr;
		min-height: 46px;
		padding: 0;
		overflow: hidden;
		border: 0;
		border-radius: var(--radius-small);
		background: var(--surface);
		color: var(--text);
		font: inherit;
	}

	.cell.today .num {
		background: var(--accent);
		color: var(--accent-contrast);
		font-weight: 600;
	}

	.cell[aria-pressed='true'] {
		box-shadow: inset 0 0 0 2px var(--accent);
	}

	.num {
		display: grid;
		place-items: center;
		font-size: 15px;
	}

	.dots {
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 3px;
	}

	.dots span {
		width: 6px;
		height: 6px;
		border-radius: 50%;
	}
</style>
