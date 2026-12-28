<script lang="ts">
	import NetWorthChart from '#lib/components/overview/NetWorthChart.svelte';
	import Segmented from '#lib/components/ui/Segmented.svelte';
	import { graphql, query, type VariablesOf } from '#lib/graphql/client.js';

	// A depot's value over time, against what its positions cost. It loads
	// its own points, so changing the range redraws the chart alone.
	let { portfolioID }: { portfolioID: string } = $props();

	const History = graphql(`
		query PortfolioHistory($id: ID!, $period: Period!) {
			portfolio(id: $id) {
				history(period: $period) {
					time
					marketValue { amount currency }
					purchaseValue { amount currency }
				}
			}
		}
	`);
	type Period = VariablesOf<typeof History>['period'];

	const ranges: { value: Period; label: string }[] = [
		{ value: 'ONE_MONTH', label: '1M' },
		{ value: 'SIX_MONTHS', label: '6M' },
		{ value: 'YEAR_TO_DATE', label: 'YTD' },
		{ value: 'ONE_YEAR', label: '1Y' },
		{ value: 'ALL_TIME', label: 'Max' }
	];
	let period = $state<Period>('ONE_YEAR');
	let points = $state<{ time: Date; netWorth: { amount: number; currency: string }; invested: { amount: number; currency: string } }[]>([]);
	let error = $state<string | null>(null);

	$effect(() => {
		const id = portfolioID;
		const p = period;
		let current = true;
		query(History, { id, period: p }).then(
			(d) => {
				if (!current) return;
				error = null;
				points = (d.portfolio?.history ?? []).map((h) => ({ time: h.time, netWorth: h.marketValue, invested: h.purchaseValue }));
			},
			(e: unknown) => {
				if (current) error = e instanceof Error ? e.message : String(e);
			}
		);
		return () => {
			current = false;
		};
	});
</script>

<section class="flex flex-col gap-3">
	<div class="flex items-center justify-between gap-3">
		<h2 class="text-sm font-semibold">Value over time</h2>
		<Segmented label="Time range" options={ranges} bind:value={period} />
	</div>
	{#if error}
		<p class="text-sm text-neg">{error}</p>
	{:else if points.some((p) => p.netWorth.amount)}
		<NetWorthChart
			{points}
			labels={{
				value: 'Market value',
				invested: 'Purchase value',
				investedLegend: 'Purchase value of the positions held',
				difference: 'Unrealized',
				aria: 'Depot value over time, compared with the purchase value'
			}}
		/>
	{:else}
		<div class="grid h-[260px] place-items-center rounded-xl border border-dashed border-line text-sm text-muted">
			Nothing held in this period.
		</div>
	{/if}
</section>
