<script lang="ts">
	import Panel from '#lib/components/ui/Panel.svelte';
	import Segmented from '#lib/components/ui/Segmented.svelte';
	import StatStrip from '#lib/components/ui/StatStrip.svelte';
	import { goto } from '$app/navigation';
	import { navigating } from '$app/state';
	import { formatDate, formatMoney, formatSignedMoney, toneOf } from '#lib/format.js';
	import type { PageProps } from './$types';

	let { data }: PageProps = $props();

	const currentYear = new Date().getFullYear();
	const years = Array.from({ length: 5 }, (_, i) => String(currentYear - i));
	let year = $derived(String(data.year));
	function loadYear(value: string) {
		goto(`?year=${value}`, { reset: false, replace: true });
	}

	const money = (amount: number) => ({ amount, currency: data.currency });
	// A sale's result before its own fees and taxes, which the costs
	// column takes off; the net is what the sale earned.
	const gross = (s: (typeof data.sales)[number]) => s.proceeds.amount + s.fees.amount + s.taxes.amount - s.costBasis.amount;
	const sum = (pick: (s: (typeof data.sales)[number]) => number) => data.sales.reduce((t, s) => t + pick(s), 0);
	const gains = $derived(sum((s) => Math.max(s.net.amount, 0)));
	const losses = $derived(sum((s) => Math.min(s.net.amount, 0)));
	const costs = $derived(sum((s) => s.fees.amount + s.taxes.amount));
	const proceeds = $derived(sum((s) => s.proceeds.amount));

	const stats = $derived([
		{ label: `Sold in ${year}`, value: formatMoney(money(proceeds)), sub: `${data.sales.length} ${data.sales.length === 1 ? 'sale' : 'sales'}, after fees and taxes` },
		{ label: 'Gains', value: formatSignedMoney(money(gains)), sub: 'sales that made money', tone: toneOf(gains) },
		{ label: 'Losses', value: formatSignedMoney(money(losses)), sub: 'sales that lost', tone: toneOf(losses) },
		{ label: 'Net', value: formatSignedMoney(data.total), sub: `after ${formatMoney(money(costs))} of fees and taxes`, tone: toneOf(data.total.amount) }
	]);

	const cell = 'py-1.5 text-right whitespace-nowrap';
</script>

<div class="mb-6 flex flex-wrap items-center gap-3">
	<div class="flex-1">
		<h1 class="text-lg font-semibold">Sales</h1>
		<p class="text-[13px] text-muted">Every completed sale of the year: what it brought in, what the units had cost, and what was left.</p>
	</div>
	<Segmented label="Year" options={years.map((y) => ({ value: y, label: y }))} bind:value={year} onchange={loadYear} />
</div>

<div class="flex flex-col gap-6 transition-opacity {navigating.to?.route.id === '/sales' ? 'opacity-60' : ''}">
	<StatStrip {stats} />

	<Panel title="Sales in {year}">
		{#if data.sales.length}
			<div class="overflow-x-auto">
				<table class="num w-full text-[13px]">
					<thead>
						<tr class="text-xs text-muted">
							<th class="pb-2 text-left font-medium">Date</th>
							<th class="w-[28%] pb-2 text-left font-medium">Security</th>
							<th class="w-[11%] pb-2 text-left font-medium">Portfolio</th>
							<th class="pb-2 text-right font-medium">Units</th>
							<th class="pb-2 text-right font-medium">Proceeds</th>
							<th class="pb-2 text-right font-medium">Cost basis</th>
							<th class="pb-2 text-right font-medium">Result</th>
							<th class="pb-2 text-right font-medium">Fees & taxes</th>
							<th class="pb-2 text-right font-medium">Net</th>
						</tr>
					</thead>
					<tbody>
						{#each data.sales as s (s.id)}
							<tr class="border-t border-line">
								<td class="py-1.5 whitespace-nowrap">{formatDate(s.time)}</td>
								<td class="max-w-0 py-1.5">
									{#if s.asset}
										<a href="/holdings/{s.asset.id}" class="block truncate hover:underline" title={s.asset.displayName}>{s.asset.displayName}</a>
									{:else}
										—
									{/if}
								</td>
								<td class="max-w-0 truncate py-1.5 text-muted">{s.portfolio?.displayName ?? '—'}</td>
								<td class={cell}>{s.units.toLocaleString('de-DE', { maximumFractionDigits: 4 })}</td>
								<td class={cell}>{formatMoney(s.proceeds)}</td>
								<td class={cell}>{formatMoney(s.costBasis)}</td>
								<td class="{cell} {toneOf(gross(s))}">{formatSignedMoney(money(gross(s)))}</td>
								<td class={cell}>{s.fees.amount + s.taxes.amount ? formatSignedMoney(money(-(s.fees.amount + s.taxes.amount))) : '—'}</td>
								<td class="{cell} font-semibold {toneOf(s.net.amount)}">{formatSignedMoney(s.net)}</td>
							</tr>
						{/each}
						<tr class="border-t border-line font-semibold">
							<td class="py-1.5" colspan="4">All sales</td>
							<td class={cell}>{formatMoney(money(proceeds))}</td>
							<td class={cell}>{formatMoney(money(sum((s) => s.costBasis.amount)))}</td>
							<td class="{cell} {toneOf(sum(gross))}">{formatSignedMoney(money(sum(gross)))}</td>
							<td class={cell}>{formatSignedMoney(money(-costs))}</td>
							<td class="{cell} {toneOf(data.total.amount)}">{formatSignedMoney(data.total)}</td>
						</tr>
					</tbody>
				</table>
			</div>
			<p class="mt-2 text-xs text-muted">
				Proceeds are what arrived after the sale's fees and taxes; the cost basis is FIFO, without purchase fees. Result is before the
				sale's fees and taxes, net is after them.
			</p>
		{:else}
			<p class="text-sm text-muted">No sale in {year}.</p>
		{/if}
	</Panel>
</div>
