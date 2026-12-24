<script lang="ts">
	import Panel from '#lib/components/ui/Panel.svelte';
	import Segmented from '#lib/components/ui/Segmented.svelte';
	import StatStrip from '#lib/components/ui/StatStrip.svelte';
	import { goto } from '$app/navigation';
	import { navigating } from '$app/state';
	import { formatDate, formatMoney, formatPercent, formatSignedMoney, toneOf } from '#lib/format.js';
	import type { PageProps } from './$types';

	let { data }: PageProps = $props();

	const currentYear = new Date().getFullYear();
	const years = Array.from({ length: 5 }, (_, i) => String(currentYear - i));
	let year = $derived(String(data.year));
	const prior = $derived(data.year - 1);
	function loadYear(value: string) {
		goto(`?year=${value}`, { reset: false, replace: true });
	}

	const currency = $derived(data.gains.currency);
	const money = (amount: number) => ({ amount, currency });
	const signed = (amount: number) => formatSignedMoney(money(amount));
	const plain = (amount: number) => formatMoney(money(amount));
	const who = $derived(data.shell?.me.activePerson?.displayName ?? '');

	// Net worth at the prior year's start, this year's start and its end.
	const [priorStart, start, end] = $derived(data.points);
	const change = $derived(end.netWorth.amount - start.netWorth.amount);
	const putIn = $derived(end.invested.amount - start.invested.amount);
	const earned = $derived(change - putIn);
	const priorChange = $derived(start.netWorth.amount - priorStart.netWorth.amount);
	const priorPutIn = $derived(start.invested.amount - priorStart.invested.amount);

	// What the schedules still expect to pay out this year.
	const expectedOf = (type: 'DIVIDEND' | 'INTEREST') =>
		data.expected.filter((f) => f.schedule.type === type).reduce((s, f) => s + f.amount.amount, 0);
	const expectedDividends = $derived(expectedOf('DIVIDEND'));
	const expectedInterest = $derived(expectedOf('INTEREST'));
	const expectedTotal = $derived(expectedDividends + expectedInterest);

	// Each portfolio's return for the year and the year before.
	const depots = $derived(
		data.portfolios
			.map((p) => ({
				id: p.id,
				name: p.displayName,
				now: p.snapshot.returnsByYear.find((r) => yearOf(r) === data.year),
				before: p.snapshot.returnsByYear.find((r) => yearOf(r) === prior)
			}))
			.filter((d) => d.now || d.before)
	);
	// A calendar year's window starts a second before 1 January.
	function yearOf(r: { from: Date; to: Date }) {
		return new Date(r.from.getTime() + 1000).getUTCFullYear();
	}
	const depotTotal = $derived(depots.reduce((s, d) => s + (d.now?.total.amount ?? 0), 0));
	const depotPriorTotal = $derived(depots.reduce((s, d) => s + (d.before?.total.amount ?? 0), 0));

	// Each cash account's year: what it held, what came and went, what it paid.
	const accounts = $derived(
		data.cashAccounts
			.map((a) => {
				const sum = (pred: (t: (typeof a.transactions)[number]) => boolean) =>
					a.transactions.filter(pred).reduce((s, t) => s + t.cashDelta.amount, 0);
				const inYear = (t: { time: Date }) => t.time.getUTCFullYear() === data.year;
				return {
					id: a.id,
					name: a.displayName,
					kind: a.kind ?? 'CASH',
					estimated: a.estimated,
					start: sum((t) => t.time.getUTCFullYear() < data.year),
					end: sum((t) => t.time.getUTCFullYear() <= data.year),
					interest: sum((t) => inYear(t) && t.type === 'INTEREST'),
					priorInterest: sum((t) => t.time.getUTCFullYear() === prior && t.type === 'INTEREST'),
					moved: sum((t) => inYear(t) && t.type !== 'INTEREST' && t.type !== 'ACCOUNT_FEES'),
					fees: sum((t) => inYear(t) && t.type === 'ACCOUNT_FEES'),
					rows: a.transactions.filter(inYear).length
				};
			})
			.filter((a) => a.rows > 0 || a.start !== 0)
	);

	const stats = $derived([
		{
			label: data.current ? 'Net worth today' : `Net worth on 31 Dec ${year}`,
			value: plain(end.netWorth.amount),
			sub: `${plain(start.netWorth.amount)} on 1 Jan`
		},
		{
			label: `Change in ${year}`,
			value: signed(change),
			sub: `${signed(putIn)} put in · ${signed(earned)} earned`,
			tone: toneOf(change)
		},
		{
			label: 'Income realized',
			value: signed(data.gains.total.amount),
			sub: expectedTotal ? `${signed(expectedTotal)} still expected` : `${signed(data.prior.total.amount)} in ${prior}`,
			tone: toneOf(data.gains.total.amount)
		},
		{
			label: 'Depots earned',
			value: signed(depotTotal),
			sub: `${signed(depotPriorTotal)} in ${prior}`,
			tone: toneOf(depotTotal)
		}
	]);

	const kindLabel: Record<string, string> = { CASH: 'Cash', SAVINGS: 'Savings', LOAN: 'Loan' };
</script>

<div class="mb-6 flex flex-wrap items-center gap-3">
	<div class="flex-1">
		<h1 class="text-lg font-semibold">{year} in review{who ? ` · ${who}` : ''}</h1>
		<p class="text-[13px] text-muted">
			Where the net worth went, what the money paid out, what the depots earned and what the accounts did.
			{#if data.current}As of {formatDate(data.end)}; ≈ marks what the schedules still expect.{/if}
		</p>
	</div>
	<div class="flex items-center gap-2 print:hidden">
		<Segmented label="Year" options={years.map((y) => ({ value: y, label: y }))} bind:value={year} onchange={loadYear} />
		<button type="button" class="h-9 rounded-lg border border-line px-3 text-[13px] hover:bg-hover" onclick={() => window.print()}>
			Print
		</button>
	</div>
</div>

<div class="flex flex-col gap-6 transition-opacity {navigating.to?.route.id === '/year' ? 'opacity-60' : ''}">
	<StatStrip {stats} />

	<div class="grid gap-5 lg:grid-cols-2 print:grid-cols-2">
		<Panel title="Where the net worth went">
			<table class="num w-full text-[13px]">
				<thead>
					<tr class="text-xs text-muted">
						<th class="pb-2 text-left font-medium"></th>
						<th class="pb-2 text-right font-medium">{year}</th>
						<th class="pb-2 text-right font-medium">{prior}</th>
					</tr>
				</thead>
				<tbody>
					<tr class="border-t border-line">
						<td class="py-1.5">On 1 January</td>
						<td class="py-1.5 text-right whitespace-nowrap">{plain(start.netWorth.amount)}</td>
						<td class="py-1.5 text-right whitespace-nowrap text-muted">{plain(priorStart.netWorth.amount)}</td>
					</tr>
					<tr class="border-t border-line">
						<td class="py-1.5">Put in from outside</td>
						<td class="py-1.5 text-right whitespace-nowrap">{signed(putIn)}</td>
						<td class="py-1.5 text-right whitespace-nowrap text-muted">{signed(priorPutIn)}</td>
					</tr>
					<tr class="border-t border-line">
						<td class="py-1.5">Earned</td>
						<td class="py-1.5 text-right whitespace-nowrap {toneOf(earned)}">{signed(earned)}</td>
						<td class="py-1.5 text-right whitespace-nowrap text-muted">{signed(priorChange - priorPutIn)}</td>
					</tr>
					<tr class="border-t border-line font-semibold">
						<td class="py-1.5">{data.current ? `Today` : 'On 31 December'}</td>
						<td class="py-1.5 text-right whitespace-nowrap">{plain(end.netWorth.amount)}</td>
						<td class="py-1.5 text-right whitespace-nowrap text-muted">{plain(start.netWorth.amount)}</td>
					</tr>
				</tbody>
			</table>
			{#if end.estimated.amount}
				<p class="mt-2 text-xs text-muted">Includes {plain(end.estimated.amount)} on estimated accounts.</p>
			{/if}
		</Panel>

		<Panel title="Income">
			<table class="num w-full text-[13px]">
				<thead>
					<tr class="text-xs text-muted">
						<th class="pb-2 text-left font-medium"></th>
						<th class="pb-2 text-right font-medium">{year}</th>
						<th class="pb-2 text-right font-medium">{prior}</th>
					</tr>
				</thead>
				<tbody>
					<tr class="border-t border-line">
						<td class="py-1.5">Dividends</td>
						<td class="py-1.5 text-right whitespace-nowrap">{signed(data.gains.dividends.amount)}</td>
						<td class="py-1.5 text-right whitespace-nowrap text-muted">{signed(data.prior.dividends.amount)}</td>
					</tr>
					<tr class="border-t border-line">
						<td class="py-1.5">Interest</td>
						<td class="py-1.5 text-right whitespace-nowrap">{signed(data.gains.interest.amount)}</td>
						<td class="py-1.5 text-right whitespace-nowrap text-muted">{signed(data.prior.interest.amount)}</td>
					</tr>
					<tr class="border-t border-line">
						<td class="py-1.5">Completed sales</td>
						<td class="py-1.5 text-right whitespace-nowrap {toneOf(data.gains.tradingGains.amount)}">{signed(data.gains.tradingGains.amount)}</td>
						<td class="py-1.5 text-right whitespace-nowrap text-muted">{signed(data.prior.tradingGains.amount)}</td>
					</tr>
					<tr class="border-t border-line font-semibold">
						<td class="py-1.5">Realized</td>
						<td class="py-1.5 text-right whitespace-nowrap">{signed(data.gains.total.amount)}</td>
						<td class="py-1.5 text-right whitespace-nowrap text-muted">{signed(data.prior.total.amount)}</td>
					</tr>
					{#if expectedTotal}
						<tr class="border-t border-dashed border-line text-muted">
							<td class="py-1.5">Still expected until 31 December</td>
							<td class="py-1.5 text-right whitespace-nowrap">≈ {signed(expectedTotal)}</td>
							<td></td>
						</tr>
						<tr class="font-semibold">
							<td class="py-1.5">With forecast</td>
							<td class="py-1.5 text-right whitespace-nowrap">{signed(data.gains.total.amount + expectedTotal)}</td>
							<td></td>
						</tr>
					{/if}
				</tbody>
			</table>
			{#if data.expected.length}
				<ul class="mt-2 flex flex-col gap-0.5 text-xs text-muted">
					{#each data.expected as f (f.schedule.id + f.date.toISOString())}
						<li class="num flex justify-between gap-3">
							<span class="truncate">{formatDate(f.date)} · {f.schedule.displayName}</span>
							<span>≈ {formatSignedMoney(f.amount)}</span>
						</li>
					{/each}
				</ul>
			{/if}
		</Panel>
	</div>

	<Panel title="Depots">
		{#if depots.length}
			<table class="num w-full text-[13px]">
				<thead>
					<tr class="text-xs text-muted">
						<th class="pb-2 text-left font-medium">Portfolio</th>
						<th class="pb-2 text-right font-medium">Sales</th>
						<th class="pb-2 text-right font-medium">Payouts</th>
						<th class="pb-2 text-right font-medium">Costs</th>
						<th class="pb-2 text-right font-medium">Value change</th>
						<th class="pb-2 text-right font-medium">Earned {year}</th>
						<th class="pb-2 text-right font-medium">Return</th>
						<th class="pb-2 text-right font-medium">Earned {prior}</th>
					</tr>
				</thead>
				<tbody>
					{#each depots as d (d.id)}
						<tr class="border-t border-line">
							<td class="py-1.5"><a href="/portfolios/{d.id}" class="hover:underline">{d.name}</a></td>
							<td class="py-1.5 text-right whitespace-nowrap">{d.now ? signed(d.now.realized.amount) : '—'}</td>
							<td class="py-1.5 text-right whitespace-nowrap">{d.now ? signed(d.now.income.amount) : '—'}</td>
							<td class="py-1.5 text-right whitespace-nowrap">{d.now ? signed(-d.now.costs.amount) : '—'}</td>
							<td class="py-1.5 text-right whitespace-nowrap">{d.now ? signed(d.now.valueChange.amount) : '—'}</td>
							<td class="py-1.5 text-right whitespace-nowrap font-semibold {d.now ? toneOf(d.now.total.amount) : ''}">{d.now ? signed(d.now.total.amount) : '—'}</td>
							<td class="py-1.5 text-right whitespace-nowrap">{d.now ? formatPercent(d.now.timeWeightedReturn) : '—'}</td>
							<td class="py-1.5 text-right whitespace-nowrap text-muted">{d.before ? signed(d.before.total.amount) : '—'}</td>
						</tr>
					{/each}
					{#if depots.length > 1}
						<tr class="border-t border-line font-semibold">
							<td class="py-1.5">All depots</td>
							<td colspan="4"></td>
							<td class="py-1.5 text-right whitespace-nowrap {toneOf(depotTotal)}">{signed(depotTotal)}</td>
							<td></td>
							<td class="py-1.5 text-right whitespace-nowrap text-muted">{signed(depotPriorTotal)}</td>
						</tr>
					{/if}
				</tbody>
			</table>
			<p class="mt-2 text-xs text-muted">
				Sales are the profit or loss of completed sales before costs; payouts are gross; value change is how the open
				positions moved net of what was bought and sold. Return is time-weighted.
			</p>
		{:else}
			<p class="text-sm text-muted">No depot had a transaction in {year}.</p>
		{/if}
	</Panel>

	<Panel title="Accounts">
		{#if accounts.length}
			<table class="num w-full text-[13px]">
				<thead>
					<tr class="text-xs text-muted">
						<th class="pb-2 text-left font-medium">Account</th>
						<th class="pb-2 text-right font-medium">1 Jan</th>
						<th class="pb-2 text-right font-medium">Moved</th>
						<th class="pb-2 text-right font-medium">Interest {year}</th>
						<th class="pb-2 text-right font-medium">Fees</th>
						<th class="pb-2 text-right font-medium">{data.current ? 'Today' : '31 Dec'}</th>
						<th class="pb-2 text-right font-medium">Interest {prior}</th>
					</tr>
				</thead>
				<tbody>
					{#each accounts as a (a.id)}
						<tr class="border-t border-line">
							<td class="py-1.5">
								<a href="/cash-accounts/{a.id}" class="hover:underline">{a.name}</a>
								<span class="ml-1.5 text-xs text-muted">{kindLabel[a.kind] ?? a.kind}{a.estimated ? ' · estimated' : ''}</span>
							</td>
							<td class="py-1.5 text-right whitespace-nowrap">{a.estimated ? '—' : plain(a.start)}</td>
							<td class="py-1.5 text-right whitespace-nowrap">{signed(a.moved)}</td>
							<td class="py-1.5 text-right whitespace-nowrap {toneOf(a.interest)}">{signed(a.interest)}</td>
							<td class="py-1.5 text-right whitespace-nowrap">{a.fees ? signed(a.fees) : '—'}</td>
							<td class="py-1.5 text-right whitespace-nowrap font-semibold">{a.estimated ? '—' : plain(a.end)}</td>
							<td class="py-1.5 text-right whitespace-nowrap text-muted">{signed(a.priorInterest)}</td>
						</tr>
					{/each}
				</tbody>
			</table>
			<p class="mt-2 text-xs text-muted">
				Moved is everything that came in and went out besides interest and fees: deposits, transfers, what the depots settled.
				Interest is net of taxes. An estimated account has no ledger balance.
			</p>
		{:else}
			<p class="text-sm text-muted">No account had a movement in {year}.</p>
		{/if}
	</Panel>

	<p class="hidden text-xs text-muted print:block">
		Money Gopher · {formatDate(new Date())} · figures from the documents imported; ≈ marks a forecast from the schedules.
	</p>
</div>
