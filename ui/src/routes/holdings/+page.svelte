<script lang="ts">
	import HoldingsTable, { holdingsOf } from '#lib/components/holdings/HoldingsTable.svelte';
	import Panel from '#lib/components/ui/Panel.svelte';
	import StatStrip from '#lib/components/ui/StatStrip.svelte';
	import { formatDate, formatMoney, formatPercent, formatSignedMoney, toneOf, type Money } from '#lib/format.js';
	import type { PageProps } from './$types';

	let { data }: PageProps = $props();

	const portfolios = $derived(data.portfolios ?? []);
	// What was held once and is not any more, most recently closed first.
	const closed = $derived(
		portfolios
			.flatMap((p) => p.snapshot.closedPositions.map((c) => ({ ...c, portfolio: p.displayName, portfolioID: p.id })))
			.sort((a, b) => b.closedAt.getTime() - a.closedAt.getTime())
	);
	let showClosed = $state(false);
	const holdings = $derived(holdingsOf(portfolios.flatMap((p) => p.snapshot.positions)));

	const sum = (values: Money[]): Money => ({
		amount: values.reduce((s, m) => s + m.amount, 0),
		currency: values[0]?.currency ?? 'EUR'
	});

	const stats = $derived.by(() => {
		const value = sum(portfolios.map((p) => p.snapshot.totalMarketValue));
		const cost = sum(portfolios.map((p) => p.snapshot.totalPurchaseValue));
		const pol = sum(portfolios.map((p) => p.snapshot.totalProfitOrLoss));
		// Value-weighted across portfolios, like the overview.
		const twr = value.amount
			? portfolios.reduce(
					(s, p) => s + p.snapshot.performance.timeWeightedReturn * p.snapshot.totalMarketValue.amount,
					0
				) / value.amount
			: 0;
		return [
			{
				label: 'Market value',
				value: formatMoney(value),
				sub: `${holdings.length} positions · ${portfolios.length} ${portfolios.length === 1 ? 'portfolio' : 'portfolios'}`
			},
			{ label: 'Cost basis', value: formatMoney(cost), sub: 'FIFO, without fees and taxes' },
			{
				label: 'Unrealized gain',
				value: formatSignedMoney(pol),
				sub: cost.amount ? formatPercent(pol.amount / cost.amount) : undefined,
				tone: toneOf(pol.amount)
			},
			{ label: 'Return, all time', value: formatPercent(twr), sub: 'time-weighted', tone: toneOf(twr) }
		];
	});
</script>

<div class="mb-6 flex flex-wrap items-center gap-3">
	<h1 class="flex-1 text-lg font-semibold">Holdings</h1>
</div>

<div class="flex flex-col gap-6">
	<StatStrip {stats} />
	<HoldingsTable {holdings} />

	{#if closed.length}
		<Panel title="No longer held">
			{#snippet aside()}
				<button type="button" class="text-xs text-muted hover:text-fg" onclick={() => (showClosed = !showClosed)}>
					{showClosed ? 'Hide' : `Show ${closed.length}`}
				</button>
			{/snippet}
			{#if showClosed}
				<table class="num w-full text-[13px]">
					<thead>
						<tr class="text-xs text-muted">
							<th class="pb-2 text-left font-medium">Security</th>
							<th class="pb-2 text-left font-medium">Portfolio</th>
							<th class="pb-2 text-right font-medium">Closed</th>
							<th class="pb-2 text-right font-medium">Sales</th>
							<th class="pb-2 text-right font-medium">Payouts</th>
							<th class="pb-2 text-right font-medium">Costs</th>
							<th class="pb-2 text-right font-medium">Earned</th>
						</tr>
					</thead>
					<tbody>
						{#each closed as c (c.portfolioID + c.asset.id)}
							<tr class="border-t border-line">
								<td class="max-w-0 py-1.5"><a href="/holdings/{c.asset.id}" class="block truncate hover:underline">{c.asset.displayName}</a></td>
								<td class="py-1.5 text-muted">{c.portfolio}</td>
								<td class="py-1.5 text-right whitespace-nowrap">{formatDate(c.closedAt)}</td>
								<td class="py-1.5 text-right whitespace-nowrap {toneOf(c.realized.amount)}">{formatSignedMoney(c.realized)}</td>
								<td class="py-1.5 text-right whitespace-nowrap">{formatSignedMoney(c.income)}</td>
								<td class="py-1.5 text-right whitespace-nowrap">{formatSignedMoney({ amount: -c.costs.amount, currency: c.costs.currency })}</td>
								<td class="py-1.5 text-right whitespace-nowrap font-semibold {toneOf(c.total.amount)}">{formatSignedMoney(c.total)}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			{:else}
				<p class="text-sm text-muted">{closed.length} {closed.length === 1 ? 'position was' : 'positions were'} sold out or redeemed. Each still has its page with every trade and payout.</p>
			{/if}
		</Panel>
	{/if}
</div>
