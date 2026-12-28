<script lang="ts">
	import { formatMoney } from '#lib/format.js';

	// A part-to-whole donut with its legend: the legend carries every name,
	// amount and share, so no slice depends on its colour alone (several of
	// the class hues sit below 3:1 against the light surface).
	export interface Slice {
		key: string;
		label: string;
		value: number;
		/** A CSS colour, normally one of the --mg-cat-* tokens. */
		color: string;
	}

	let { slices, currency, label }: { slices: Slice[]; currency: string; label: string } = $props();

	const R = 48;
	const C = 2 * Math.PI * R;
	// The surface shows through a sliver between slices, so neighbours
	// never touch.
	const GAP = 1.6;

	const total = $derived(slices.reduce((s, x) => s + x.value, 0));
	const arcs = $derived.by(() => {
		let offset = 0;
		return slices.map((s) => {
			const len = total ? (s.value / total) * C : 0;
			const arc = { ...s, share: total ? s.value / total : 0, dash: Math.max(len - GAP, 0.01), offset };
			offset += len;
			return arc;
		});
	});

	let active = $state<string | null>(null);
	const shown = $derived(arcs.find((a) => a.key === active) ?? null);
	const pct = (share: number) => `${(share * 100).toFixed(1)}%`;
</script>

<div class="flex flex-wrap items-center gap-5">
	<svg
		viewBox="0 0 120 120"
		class="size-36 shrink-0"
		role="img"
		aria-label="{label}: {arcs.map((a) => `${a.label} ${pct(a.share)}`).join(', ')}"
	>
		<g transform="rotate(-90 60 60)">
			{#each arcs as a (a.key)}
				<circle
					cx="60"
					cy="60"
					r={R}
					fill="none"
					stroke={a.color}
					stroke-width={active === a.key ? 18 : 15}
					stroke-dasharray="{a.dash} {C}"
					stroke-dashoffset={-a.offset}
					opacity={active && active !== a.key ? 0.35 : 1}
					class="cursor-default transition-[opacity,stroke-width] duration-150"
					role="presentation"
					onmouseenter={() => (active = a.key)}
					onmouseleave={() => (active = null)}
				/>
			{/each}
		</g>
		<text x="60" y="56" text-anchor="middle" class="fill-muted text-[8px]">{shown ? shown.label : 'Total'}</text>
		<text x="60" y="70" text-anchor="middle" class="num fill-fg text-[11px] font-semibold">
			{shown ? pct(shown.share) : formatMoney({ amount: total, currency })}
		</text>
	</svg>

	<ul class="num min-w-48 flex-1 text-[13px]">
		{#each arcs as a (a.key)}
			<li
				class="grid grid-cols-[0.75rem_1fr_auto_3.5rem] items-center gap-2.5 rounded-md border-t border-line px-1 py-1.5 first:border-t-0 {active ===
				a.key
					? 'bg-raised'
					: ''}"
				onmouseenter={() => (active = a.key)}
				onmouseleave={() => (active = null)}
			>
				<span class="size-2.5 rounded-[3px]" style="background: {a.color}"></span>
				<span class="truncate">{a.label}</span>
				<span>{formatMoney({ amount: a.value, currency })}</span>
				<span class="text-right text-muted">{pct(a.share)}</span>
			</li>
		{/each}
	</ul>
</div>
