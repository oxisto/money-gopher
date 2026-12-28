<script lang="ts" module>
	import { graphql, type ResultOf, type VariablesOf } from '#lib/graphql/client.js';

	const History = graphql(`
		query PortfolioHistory($id: ID!, $period: Period!, $at: Time) {
			portfolio(id: $id) {
				snapshot(time: $at) {
					returns(period: $period) {
						total { amount currency }
						timeWeightedReturn
					}
				}
				history(period: $period, at: $at) {
					time
					marketValue { amount currency }
					purchaseValue { amount currency }
				}
			}
		}
	`);
	export type Period = VariablesOf<typeof History>['period'];
	export type PeriodReturns = NonNullable<ResultOf<typeof History>['portfolio']>['snapshot']['returns'];
	// The end of a local calendar day, so a day's bookings count.
	export function endOfDay(date: string): Date {
		const [y, m, d] = date.split('-').map(Number);
		return new Date(y, m - 1, d, 23, 59, 59);
	}
</script>

<script lang="ts">
	import NetWorthChart from '#lib/components/overview/NetWorthChart.svelte';
	import Segmented from '#lib/components/ui/Segmented.svelte';
	import { query } from '#lib/graphql/client.js';

	// A depot's value over time, against what its positions cost, over the
	// range ending at the page's date (or now). It loads its own points, so
	// changing the range redraws the chart alone; the range and its returns
	// are bindable for the page's figures. Clicking the chart, or picking a
	// date, moves the page to that date.
	let {
		portfolioID,
		at = null,
		onpick,
		period = $bindable('ONE_YEAR'),
		returns = $bindable(null)
	}: {
		portfolioID: string;
		/** The date the page shows, as YYYY-MM-DD; null for today. */
		at?: string | null;
		onpick: (date: string | null) => void;
		period?: Period;
		returns?: PeriodReturns | null;
	} = $props();

	const ranges: { value: Period; label: string }[] = [
		{ value: 'ONE_MONTH', label: '1M' },
		{ value: 'SIX_MONTHS', label: '6M' },
		{ value: 'YEAR_TO_DATE', label: 'YTD' },
		{ value: 'ONE_YEAR', label: '1Y' },
		{ value: 'ALL_TIME', label: 'Max' }
	];
	function ymd(t: Date): string {
		const pad = (n: number) => String(n).padStart(2, '0');
		return `${t.getFullYear()}-${pad(t.getMonth() + 1)}-${pad(t.getDate())}`;
	}
	const today = ymd(new Date());

	let points = $state<{ time: Date; netWorth: { amount: number; currency: string }; invested: { amount: number; currency: string } }[]>([]);
	let error = $state<string | null>(null);

	$effect(() => {
		const id = portfolioID;
		const p = period;
		const end = at ? endOfDay(at) : null;
		let current = true;
		query(History, { id, period: p, at: end }).then(
			(d) => {
				if (!current) return;
				error = null;
				returns = d.portfolio?.snapshot.returns ?? null;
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
		<div class="flex flex-wrap items-center gap-2">
			<label class="flex items-center gap-1.5 text-xs text-muted">
				As of
				<input
					type="date"
					class="h-8 rounded-lg border border-line bg-surface px-2 text-xs text-fg"
					max={today}
					value={at ?? today}
					onchange={(e) => {
						const v = e.currentTarget.value;
						onpick(!v || v >= today ? null : v);
					}}
				/>
			</label>
			<Segmented label="Time range" options={ranges} bind:value={period} />
		</div>
	</div>
	{#if error}
		<p class="text-sm text-neg">{error}</p>
	{:else if points.some((p) => p.netWorth.amount)}
		<NetWorthChart
			{points}
			onpick={(t) => {
				const d = ymd(t);
				onpick(d >= today ? null : d);
			}}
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
