<script lang="ts">
	import { formatMoney, formatMoneyCompact, type Money } from '#lib/format.js';

	interface Point {
		time: Date;
		netWorth: Money;
		invested: Money;
		/** The declared part of netWorth: estimated accounts, no history. */
		estimated?: Money;
	}

	// The labels default to the net worth's; a depot names its own lines.
	let {
		points,
		onpick,
		labels = {
			value: 'Net worth',
			invested: 'Invested',
			investedLegend: 'Invested (deposits − withdrawals)',
			difference: 'Earned',
			aria: 'Net worth over time, compared with invested capital'
		}
	}: {
		points: Point[];
		/** Called with a point's time when the chart is clicked there. */
		onpick?: (time: Date) => void;
		labels?: { value: string; invested: string; investedLegend: string; difference: string; aria: string };
	} = $props();

	// The SVG is stretched to the container (preserveAspectRatio="none"), so
	// it is drawn in a fixed 1000×H box; anything that must not stretch —
	// labels, the hover dot — is HTML positioned in percent on top.
	const W = 1000;
	const H = 260;
	const PAD = 10;

	const scale = $derived.by(() => {
		const values = points.flatMap((p) => [p.netWorth.amount, p.invested.amount]);
		const lo = Math.min(...values);
		const hi = Math.max(...values);
		const pad = (hi - lo) * 0.08 || Math.abs(hi) * 0.05 || 100;
		// Padding must not invent a negative axis for values that never are.
		return { lo: lo >= 0 ? Math.max(0, lo - pad) : lo - pad, hi: hi + pad };
	});

	const x = (i: number) => (points.length < 2 ? 0 : (i / (points.length - 1)) * W);
	const y = (v: number) => PAD + (1 - (v - scale.lo) / (scale.hi - scale.lo)) * (H - 2 * PAD);
	const path = (values: number[]) =>
		values.map((v, i) => `${i ? 'L' : 'M'}${x(i).toFixed(1)},${y(v).toFixed(1)}`).join(' ');

	const line = $derived(path(points.map((p) => p.netWorth.amount)));
	const invested = $derived(path(points.map((p) => p.invested.amount)));
	// What is tracked, below the declared estimates: drawn as the solid
	// line, with the estimated part as a hatched band up to the total.
	const hasEstimate = $derived(points.some((p) => p.estimated?.amount));
	const tracked = $derived(path(points.map((p) => p.netWorth.amount - (p.estimated?.amount ?? 0))));
	const band = $derived.by(() => {
		if (!hasEstimate) return '';
		const up = points.map((p, i) => `${i ? 'L' : 'M'}${x(i).toFixed(1)},${y(p.netWorth.amount).toFixed(1)}`);
		const down = [...points]
			.reverse()
			.map((p, j) => `L${x(points.length - 1 - j).toFixed(1)},${y(p.netWorth.amount - (p.estimated?.amount ?? 0)).toFixed(1)}`);
		return `${up.join(' ')} ${down.join(' ')} Z`;
	});
	const currency = $derived(points[0]?.netWorth.currency ?? 'EUR');

	const yLabels = $derived(
		[scale.hi, (scale.hi + scale.lo) / 2, scale.lo].map((v) =>
			formatMoneyCompact({ amount: v, currency })
		)
	);

	const xLabels = $derived.by(() => {
		if (points.length < 2) return [];
		const span = points[points.length - 1].time.getTime() - points[0].time.getTime();
		const fmt = new Intl.DateTimeFormat(
			undefined,
			span > 400 * 864e5 ? { month: 'short', year: 'numeric' } : { month: 'short', day: 'numeric' }
		);
		return [0, 0.25, 0.5, 0.75, 1].map((f) => fmt.format(points[Math.round(f * (points.length - 1))].time));
	});

	let hover = $state<number | null>(null);

	function track(event: MouseEvent) {
		const rect = (event.currentTarget as HTMLElement).getBoundingClientRect();
		const f = Math.min(1, Math.max(0, (event.clientX - rect.left) / rect.width));
		hover = Math.round(f * (points.length - 1));
	}

	const hovered = $derived(hover === null ? null : points[hover]);
	const dateFmt = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' });
</script>

<div class="flex flex-col gap-2">
	<div
		class="relative h-[260px] touch-none {onpick ? 'cursor-pointer' : ''}"
		role="img"
		aria-label={labels.aria}
		onpointermove={track}
		onpointerleave={() => (hover = null)}
		onclick={(e) => {
			if (!onpick) return;
			track(e);
			if (hover !== null) onpick(points[hover].time);
		}}
	>
		<svg viewBox="0 0 {W} {H}" preserveAspectRatio="none" class="block h-full w-full" aria-hidden="true">
			{#each [PAD, H / 2, H - PAD] as gy (gy)}
				<line x1="0" x2={W} y1={gy} y2={gy} class="stroke-line" vector-effect="non-scaling-stroke" />
			{/each}
			<path d="{hasEstimate ? tracked : line} L{W},{H} L0,{H} Z" class="fill-accent-soft" />
			{#if hasEstimate}
				<path d={band} class="fill-gold/20" />
				<path d={line} fill="none" class="stroke-gold" stroke-width="1.5" stroke-dasharray="3 3" vector-effect="non-scaling-stroke" />
			{/if}
			<path
				d={invested}
				fill="none"
				class="stroke-muted"
				stroke-width="1.5"
				stroke-dasharray="4 4"
				vector-effect="non-scaling-stroke"
			/>
			<path d={hasEstimate ? tracked : line} fill="none" class="stroke-accent" stroke-width="2" vector-effect="non-scaling-stroke" />
		</svg>

		<div class="num pointer-events-none absolute inset-y-0 right-0 flex flex-col justify-between text-[11px] text-muted">
			{#each yLabels as label, i (i)}
				<span class="bg-surface pl-1">{label}</span>
			{/each}
		</div>

		{#if hovered && hover !== null}
			{@const left = (x(hover) / W) * 100}
			<div class="pointer-events-none absolute inset-y-0 w-px bg-line-strong" style="left: {left}%"></div>
			<div
				class="pointer-events-none absolute size-2.5 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-surface bg-accent"
				style="left: {left}%; top: {(y(hovered.netWorth.amount) / H) * 100}%"
			></div>
			<div
				class="num pointer-events-none absolute top-2 z-10 w-52 rounded-lg border border-line bg-surface px-3 py-2 text-xs shadow-lg"
				style={left > 60 ? `right: ${100 - left + 1.5}%` : `left: ${left + 1.5}%`}
			>
				<div class="mb-1 font-medium">{dateFmt.format(hovered.time)}</div>
				<div class="flex justify-between gap-3">
					<span class="text-muted">{labels.value}</span>{formatMoney(hovered.netWorth)}
				</div>
				{#if hovered.estimated?.amount}
					<div class="flex justify-between gap-3">
						<span class="text-muted">of which estimated</span>≈ {formatMoney(hovered.estimated)}
					</div>
				{/if}
				<div class="flex justify-between gap-3">
					<span class="text-muted">{labels.invested}</span>{formatMoney(hovered.invested)}
				</div>
				<div class="flex justify-between gap-3">
					<span class="text-muted">{labels.difference}</span>
					<span class={hovered.netWorth.amount < hovered.invested.amount ? 'text-neg' : 'text-pos'}>
						{formatMoney({
							amount: hovered.netWorth.amount - hovered.invested.amount,
							currency: hovered.netWorth.currency
						})}
					</span>
				</div>
			</div>
		{/if}
	</div>

	<div class="flex justify-between text-[11px] text-muted">
		{#each xLabels as label, i (i)}
			<span>{label}</span>
		{/each}
	</div>
	<div class="flex flex-wrap gap-4 text-xs text-muted">
		<span class="flex items-center gap-1.5"><span class="h-0.5 w-3.5 bg-accent"></span>{hasEstimate ? 'Tracked' : labels.value}</span>
		{#if hasEstimate}
			<span class="flex items-center gap-1.5">
				<span class="h-2.5 w-3.5 rounded-sm bg-gold/30"></span>≈ estimated balances
			</span>
		{/if}
		<span class="flex items-center gap-1.5">
			<span class="w-3.5 border-t-2 border-dashed border-muted"></span>{labels.investedLegend}
		</span>
	</div>
</div>
