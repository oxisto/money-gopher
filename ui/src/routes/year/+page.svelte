<script lang="ts">
	import Panel from '#lib/components/ui/Panel.svelte';
	import Segmented from '#lib/components/ui/Segmented.svelte';
	import StatStrip from '#lib/components/ui/StatStrip.svelte';
	import { goto } from '$app/navigation';
	import { navigating } from '$app/state';
	import { formatDate, formatMoney, formatMoneyCompact, formatPercent, formatSignedMoney, toneOf } from '#lib/format.js';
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
	const compact = (amount: number) => formatMoneyCompact(money(amount));
	const who = $derived(data.shell?.me.activePerson?.displayName ?? '');
	const endLabel = $derived(data.current ? 'today' : '31 Dec');

	// Net worth at the prior year's start, this year's start and its end.
	const [priorStart, start, end] = $derived(data.ends);
	const change = $derived(end.netWorth.amount - start.netWorth.amount);
	const putIn = $derived(end.invested.amount - start.invested.amount);
	const earned = $derived(change - putIn);
	const priorChange = $derived(start.netWorth.amount - priorStart.netWorth.amount);
	const priorPutIn = $derived(start.invested.amount - priorStart.invested.amount);
	const priorEarned = $derived(priorChange - priorPutIn);

	// What paid out, split by what it was: rent is a dividend on a property.
	type Entry = (typeof data.gains.entries)[number];
	const isRent = (e: Entry) => e.type === 'DIVIDEND' && e.asset?.kind === 'PROPERTY';
	const sumOf = (entries: Entry[], pred: (e: Entry) => boolean) =>
		entries.filter(pred).reduce((s, e) => s + e.amount.amount, 0);

	// What the schedules still expect to pay out this year.
	const expectedTotal = $derived(data.expected.reduce((s, f) => s + f.amount.amount, 0));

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
	const sumDepots = (key: 'realized' | 'valueChange' | 'costs' | 'total', when: 'now' | 'before') =>
		depots.reduce((s, d) => s + (d[when]?.[key].amount ?? 0), 0);
	const valueChange = $derived(sumDepots('valueChange', 'now'));
	const priorValueChange = $derived(sumDepots('valueChange', 'before'));
	const depotTotal = $derived(sumDepots('total', 'now'));
	const depotPriorTotal = $derived(sumDepots('total', 'before'));
	// Sales are the depots' realized figure, before their fees and taxes,
	// which the costs line takes off; realizedGains' sales are after them.
	const split = (g: typeof data.gains | typeof data.prior, sales: number) => ({
		dividends: g.dividends.amount,
		interest: g.interest.amount,
		rent: g.rent.amount,
		rentTax: g.rentTax.amount,
		sales
	});
	const income = $derived(split(data.gains, sumDepots('realized', 'now')));
	const priorIncome = $derived(split(data.prior, sumDepots('realized', 'before')));
	const paidOut = $derived(income.dividends + income.interest);
	const priorPaidOut = $derived(priorIncome.dividends + priorIncome.interest);

	// The cash accounts as one row beside the depots: interest received as
	// payouts, loan interest and fees as costs.
	const accountsRow = $derived.by(() => {
		const received = accounts.reduce((s, a) => s + Math.max(a.interest, 0), 0);
		const paid = accounts.reduce((s, a) => s + Math.min(a.interest, 0) - a.fees, 0);
		const before = accounts.reduce((s, a) => s + a.priorInterest, 0);
		return { received, costs: paid, total: received + paid, before };
	});
	const everything = $derived(depotTotal + accountsRow.total);
	const priorEverything = $derived(depotPriorTotal + accountsRow.before);

	// The accounts' year: balances, interest, fees, and the taxes withheld
	// on everything that settled there.
	const inYearOf = (y: number) => (t: { time: Date }) => t.time.getUTCFullYear() === y;
	const accounts = $derived(
		data.cashAccounts
			.map((a) => {
				const sum = (pred: (t: (typeof a.transactions)[number]) => boolean) =>
					a.transactions.filter(pred).reduce((s, t) => s + t.cashDelta.amount, 0);
				const inYear = inYearOf(data.year);
				return {
					id: a.id,
					name: a.displayName,
					kind: a.kind ?? 'CASH',
					estimated: a.estimated,
					start: sum((t) => t.time.getUTCFullYear() < data.year),
					end: sum((t) => t.time.getUTCFullYear() <= data.year),
					interest: sum((t) => inYear(t) && t.type === 'INTEREST'),
					priorInterest: sum((t) => t.time.getUTCFullYear() === prior && t.type === 'INTEREST'),
					fees: sum((t) => inYear(t) && t.type === 'ACCOUNT_FEES'),
					rows: a.transactions.filter(inYear).length
				};
			})
			.filter((a) => a.rows > 0 || a.start !== 0)
	);
	// The ledgers' year: interest paid on loans, the fees of everything,
	// the taxes withheld on payouts and the taxes charged on sales. The
	// dividends and interest above are net of withholding already, so the
	// costs that are still to subtract are fees and the sales' taxes.
	type Ledger = (typeof data.cashAccounts)[number]['transactions'][number];
	const ledgerOf = (y: number) => {
		const rows: Ledger[] = data.cashAccounts.flatMap((a) => a.transactions.filter(inYearOf(y)));
		const sum = (pred: (t: Ledger) => boolean, pick: (t: Ledger) => number) =>
			rows.filter(pred).reduce((s, t) => s + pick(t), 0);
		return {
			loanInterest: sum((t) => t.type === 'INTEREST' && t.cashDelta.amount < 0, (t) => t.cashDelta.amount),
			fees: sum(() => true, (t) => t.fees.amount) - sum((t) => t.type === 'ACCOUNT_FEES', (t) => t.cashDelta.amount),
			saleTaxes: sum((t) => t.type === 'SELL', (t) => t.taxes.amount),
			withheld: sum((t) => t.type === 'DIVIDEND' || t.type === 'INTEREST', (t) => t.taxes.amount)
		};
	};
	const ledger = $derived(ledgerOf(data.year));
	const priorLedger = $derived(ledgerOf(prior));
	const costs = $derived(ledger.fees + ledger.saleTaxes);
	const priorCosts = $derived(priorLedger.fees + priorLedger.saleTaxes);
	// What the bridge's "earned" holds beyond the parts named: tax refunds,
	// rounding, a cash event the books class as neither.
	const partsSum = (i: typeof income, paid: number, loan: number, vc: number, c: number) =>
		paid + loan + i.rent + i.sales + vc - c;
	const other = $derived(earned - partsSum(income, paidOut, ledger.loanInterest, valueChange, costs));
	const priorOther = $derived(
		priorEarned - partsSum(priorIncome, priorPaidOut, priorLedger.loanInterest, priorValueChange, priorCosts)
	);
	// Earned after the income tax assumed on rent: the green figure, so
	// that the parts add up to it.
	const earnedNet = $derived(earned - income.rentTax);
	const priorEarnedNet = $derived(priorEarned - priorIncome.rentTax);

	const stats = $derived([
		{
			label: data.current ? 'Net worth today' : `Net worth on 31 Dec ${year}`,
			value: plain(end.netWorth.amount),
			sub: `${plain(start.netWorth.amount)} on 1 Jan`
		},
		{
			label: `Change in ${year}`,
			value: signed(change),
			sub: `${signed(putIn)} put in · ${signed(earnedNet)} earned${income.rentTax ? ' after tax assumed' : ''}`,
			tone: toneOf(change)
		},
		{
			label: income.rentTax ? `Earned in ${year}, after tax assumed on rent` : `Earned in ${year}`,
			value: signed(earnedNet),
			sub: `${signed(paidOut + income.rent - income.rentTax + income.sales)} paid out and sold · ${signed(valueChange)} value change${ledger.loanInterest ? ` · ${signed(ledger.loanInterest)} loan interest` : ''}`,
			tone: toneOf(earnedNet)
		}
	]);

	// ── Charts ──────────────────────────────────────────────────────────
	// The net worth through the year, one point per month end.
	const line = $derived.by(() => {
		const pts = data.monthly;
		const values = pts.flatMap((p) => [p.netWorth.amount, p.invested.amount]);
		const lo = Math.min(...values);
		const hi = Math.max(...values);
		const pad = (hi - lo || 1) * 0.08;
		const y = (v: number) => 8 + ((hi + pad - v) / (hi + 2 * pad - lo)) * 104;
		const x = (i: number) => 4 + (i / Math.max(pts.length - 1, 1)) * 292;
		const path = (key: 'netWorth' | 'invested') => pts.map((p, i) => `${i ? 'L' : 'M'}${x(i).toFixed(1)} ${y(p[key].amount).toFixed(1)}`).join(' ');
		return { pts, x, y, net: path('netWorth'), invested: path('invested'), lo, hi };
	});

	// The net worth by kind at the year's end and the year before.
	const KINDS: Record<string, { label: string; color: string }> = {
		STOCK: { label: 'Stocks', color: 'bg-accent' },
		ETF: { label: 'ETFs', color: 'bg-accent/75' },
		FUND: { label: 'Funds', color: 'bg-accent/60' },
		BOND: { label: 'Bonds', color: 'bg-accent/45' },
		PROPERTY: { label: 'Property', color: 'bg-accent/30' },
		VEHICLE: { label: 'Vehicles', color: 'bg-accent/20' },
		OTHER: { label: 'Other', color: 'bg-accent/15' },
		CASH: { label: 'Cash', color: 'bg-gold' }
	};
	const ORDER = Object.keys(KINDS);
	const allocationOf = (point: typeof end) => {
		const held = point.allocation.filter((s) => s.kind !== 'LOAN' && s.value.amount > 0);
		const total = held.reduce((s, x) => s + x.value.amount, 0);
		const loans = point.allocation.filter((s) => s.kind === 'LOAN').reduce((s, x) => s + x.value.amount, 0);
		const slices = held
			.map((s) => ({ kind: s.kind, value: s.value.amount, share: total ? s.value.amount / total : 0, ...(KINDS[s.kind] ?? KINDS.OTHER) }))
			.sort((a, b) => ORDER.indexOf(a.kind) - ORDER.indexOf(b.kind));
		return { slices, total, loans };
	};
	const allocation = $derived(allocationOf(end));
	const priorAllocation = $derived(allocationOf(start));
	const priorShare = (kind: string) => priorAllocation.slices.find((s) => s.kind === kind)?.share ?? 0;

	// What was earned, as bars: this year wide, the year before thin.
	const parts = $derived([
		{ label: 'Dividends & interest', now: paidOut, before: priorPaidOut },
		{ label: income.rentTax ? 'Rent, after tax assumed' : 'Rent', now: income.rent - income.rentTax, before: priorIncome.rent - priorIncome.rentTax },
		{ label: 'Loan interest', now: ledger.loanInterest, before: priorLedger.loanInterest },
		{ label: 'Sales', now: income.sales, before: priorIncome.sales },
		{ label: 'Value change', now: valueChange, before: priorValueChange },
		{ label: 'Fees and sale taxes', now: -costs, before: -priorCosts }
	].filter((p) => p.now || p.before || p.label !== 'Loan interest'));
	const partScale = $derived(Math.max(1, ...parts.flatMap((p) => [Math.abs(p.now), Math.abs(p.before)])));

	// What paid out each month, this year and the year before.
	const months = ['J', 'F', 'M', 'A', 'M', 'J', 'J', 'A', 'S', 'O', 'N', 'D'];
	const byMonth = (entries: Entry[]) =>
		months.map((_, m) => ({
			paid: sumOf(entries, (e) => e.time.getUTCMonth() === m && !isRent(e) && e.type !== 'SELL'),
			rent: sumOf(entries, (e) => e.time.getUTCMonth() === m && isRent(e))
		}));
	const monthly = $derived(byMonth(data.gains.entries));
	const priorMonthly = $derived(byMonth(data.prior.entries));
	const monthScale = $derived(
		Math.max(1, ...monthly.map((m) => m.paid + m.rent), ...priorMonthly.map((m) => m.paid + m.rent))
	);

	// The securities that moved the year most, either way.
	const movers = $derived([...data.movers].sort((a, b) => b.returns.total.amount - a.returns.total.amount));
	const winners = $derived(movers.filter((m) => m.returns.total.amount > 0).slice(0, 3));
	const losers = $derived(movers.filter((m) => m.returns.total.amount < 0).slice(-3).reverse());

	// What is held at the year's end, largest first, with its share.
	const holdings = $derived.by(() => {
		const total = end.holdings.reduce((s, h) => s + h.value.amount, 0);
		return end.holdings.map((h) => ({ ...h, share: total ? h.value.amount / total : 0 }));
	});

	const kindLabel: Record<string, string> = { CASH: 'Cash', SAVINGS: 'Savings', LOAN: 'Loan' };
	const cell = 'py-1 text-right whitespace-nowrap';
</script>

<div class="mb-5 flex flex-wrap items-center gap-3">
	<div class="flex-1">
		<h1 class="text-lg font-semibold">{year} in review{who ? ` · ${who}` : ''}</h1>
		<p class="text-[13px] text-muted print:hidden">
			The year on one page, the details on the next.
			{#if data.current}As of {formatDate(data.end)}; ≈ marks what the schedules still expect.{/if}
		</p>
		<p class="hidden text-[13px] text-muted print:block">
			{data.current ? `As of ${formatDate(data.end)}` : `1 January to 31 December ${year}`} · figures from the documents imported
		</p>
	</div>
	<div class="flex items-center gap-2 print:hidden">
		<Segmented label="Year" options={years.map((y) => ({ value: y, label: y }))} bind:value={year} onchange={loadYear} />
		<button type="button" class="h-9 rounded-lg border border-line px-3 text-[13px] hover:bg-hover" onclick={() => window.print()}>
			Print
		</button>
	</div>
</div>

<div class="flex flex-col gap-5 transition-opacity print:gap-3 {navigating.to?.route.id === '/year' ? 'opacity-60' : ''}">
	<StatStrip {stats} />

	<div class="grid gap-5 lg:grid-cols-2 print:grid-cols-2 print:gap-3">
		<Panel title="Net worth through the year">
			<svg viewBox="0 0 300 120" class="h-auto w-full" role="img" aria-label="Net worth at each month's end of {year}">
				<line x1="4" x2="296" y1={line.y(line.lo)} y2={line.y(line.lo)} class="stroke-line" stroke-width="0.5" />
				<path d={line.invested} fill="none" class="stroke-muted" stroke-width="1" stroke-dasharray="3 2" />
				<path d={line.net} fill="none" class="stroke-accent" stroke-width="2" stroke-linejoin="round" />
				{#each line.pts as p, i (p.time.toISOString())}
					{#if i === 0 || i === line.pts.length - 1}
						<circle cx={line.x(i)} cy={line.y(p.netWorth.amount)} r="2.5" class="fill-accent" />
					{/if}
				{/each}
			</svg>
			<div class="num mt-1 flex justify-between text-xs text-muted">
				<span>1 Jan · {compact(start.netWorth.amount)}</span>
				<span class="text-fg">{endLabel} · {compact(end.netWorth.amount)}</span>
			</div>
			<p class="mt-1 text-xs text-muted">Solid: net worth. Dashed: what was put in from outside.</p>
		</Panel>

		<Panel title="What it is made of">
			{#if allocation.slices.length}
				{#each [{ label: endLabel, a: allocation }, { label: `1 Jan`, a: priorAllocation }] as row (row.label)}
					<div class="mb-2">
						<div class="num mb-1 flex justify-between text-xs text-muted">
							<span>{row.label}</span>
							<span>{compact(row.a.total)}</span>
						</div>
						<div class="flex h-2.5 gap-0.5 overflow-hidden rounded-full" aria-hidden="true">
							{#each row.a.slices as s (s.kind)}
								<span class={s.color} style="flex: {s.share} 1 0"></span>
							{/each}
						</div>
					</div>
				{/each}
				<ul class="num text-[13px]">
					{#each allocation.slices as s (s.kind)}
						<li class="grid grid-cols-[0.75rem_1fr_auto_2.75rem_2.75rem] items-center gap-2.5 border-t border-line py-1">
							<span class="size-2.5 rounded-[3px] {s.color}"></span>
							<span class="truncate">{s.label}</span>
							<span>{plain(s.value)}</span>
							<span class="text-right">{(s.share * 100).toFixed(0)}%</span>
							<span class="text-right text-muted">{(priorShare(s.kind) * 100).toFixed(0)}%</span>
						</li>
					{/each}
					{#if allocation.loans}
						<li class="grid grid-cols-[0.75rem_1fr_auto_2.75rem_2.75rem] items-center gap-2.5 border-t border-line py-1 text-muted">
							<span class="size-2.5 rounded-[3px] bg-neg"></span>
							<span>Loans</span>
							<span>{plain(allocation.loans)}</span>
							<span></span>
							<span></span>
						</li>
					{/if}
				</ul>
				<p class="mt-1 text-xs text-muted">Share of what is held, {endLabel} and on 1 January.</p>
			{:else}
				<p class="text-sm text-muted">Nothing held.</p>
			{/if}
		</Panel>

		<Panel title="Where the earned money came from">
			<div class="num flex flex-col gap-1.5 text-[13px]" role="img" aria-label="What was earned in {year} by source, against {prior}">
				{#each parts as p (p.label)}
					{@const w = (v: number) => (Math.abs(v) / partScale) * 50}
					<div class="grid grid-cols-[9rem_1fr_5.5rem] items-center gap-2">
						<span class="truncate">{p.label}</span>
						<div class="relative h-5">
							<span class="absolute inset-y-0 left-1/2 w-px bg-line"></span>
							<span
								class="absolute top-0 h-2.5 rounded-[3px] {p.now < 0 ? 'bg-neg' : 'bg-accent'}"
								style="width: {w(p.now)}%; {p.now < 0 ? `right: 50%` : `left: 50%`}"
							></span>
							<span
								class="absolute bottom-0 h-1 rounded-[2px] bg-muted/50"
								style="width: {w(p.before)}%; {p.before < 0 ? `right: 50%` : `left: 50%`}"
							></span>
						</div>
						<span class="text-right whitespace-nowrap {toneOf(p.now)}">{signed(p.now)}</span>
					</div>
				{/each}
			</div>
			<p class="mt-1 text-xs text-muted">
				Wide: {year}. Thin: {prior}. Dividends and interest after withholding, rent after the income tax assumed.
				{#if other}Not shown: {signed(other)} of refunds and other items.{/if}
			</p>
		</Panel>

		<Panel title="What paid out, by month">
			<svg viewBox="0 0 300 110" class="h-auto w-full" role="img" aria-label="Dividends, interest and rent per month of {year}, against {prior}">
				{#each monthly as m, i (i)}
					{@const x = 6 + i * 24.5}
					{@const h = (v: number) => (v / monthScale) * 84}
					{@const p = priorMonthly[i]}
					<rect x={x} y={96 - h(m.paid)} width="12" height={h(m.paid)} rx="1.5" class="fill-accent" />
					<rect x={x} y={96 - h(m.paid) - h(m.rent)} width="12" height={h(m.rent)} rx="1.5" class="fill-accent/35" />
					<rect x={x + 13.5} y={96 - h(p.paid + p.rent)} width="4" height={h(p.paid + p.rent)} rx="1" class="fill-muted/50" />
					<text x={x + 8} y="107" class="fill-muted" font-size="8" text-anchor="middle">{months[i]}</text>
				{/each}
				<line x1="4" x2="296" y1="96" y2="96" class="stroke-line" stroke-width="0.5" />
			</svg>
			<p class="mt-1 text-xs text-muted">
				Dark: dividends and interest. Light: rent. Thin: {prior}.
				{#if expectedTotal}≈ {signed(expectedTotal)} still expected until 31 December.{/if}
			</p>
		</Panel>
	</div>

	<!-- Page two: the details. -->
	<div class="flex flex-col gap-5 print:gap-3 print:break-before-page">
		<div class="grid gap-5 lg:grid-cols-2 print:grid-cols-2 print:gap-3">
			<Panel title="Earned, line by line">
				<table class="num w-full text-[13px]">
					<thead>
						<tr class="text-xs text-muted">
							<th class="pb-1 text-left font-medium"></th>
							<th class="pb-1 text-right font-medium">{year}</th>
							<th class="pb-1 text-right font-medium">{prior}</th>
						</tr>
					</thead>
					<tbody>
						<tr class="border-t border-line">
							<td class="py-1">Dividends & coupons</td>
							<td class={cell}>{signed(income.dividends)}</td>
							<td class="{cell} text-muted">{signed(priorIncome.dividends)}</td>
						</tr>
						<tr class="border-t border-line">
							<td class="py-1">Interest</td>
							<td class={cell}>{signed(income.interest)}</td>
							<td class="{cell} text-muted">{signed(priorIncome.interest)}</td>
						</tr>
						{#if income.rent || priorIncome.rent}
							<tr class="border-t border-line">
								<td class="py-1">Rent{income.rent ? `, after ${Math.round((income.rentTax / income.rent) * 100)}% income tax assumed` : ''}</td>
								<td class={cell}>{signed(income.rent - income.rentTax)}</td>
								<td class="{cell} text-muted">{signed(priorIncome.rent - priorIncome.rentTax)}</td>
							</tr>
						{/if}
						{#if ledger.loanInterest || priorLedger.loanInterest}
							<tr class="border-t border-line">
								<td class="py-1">Loan interest</td>
								<td class="{cell} {toneOf(ledger.loanInterest)}">{signed(ledger.loanInterest)}</td>
								<td class="{cell} text-muted">{signed(priorLedger.loanInterest)}</td>
							</tr>
						{/if}
						<tr class="border-t border-line">
							<td class="py-1">Completed sales</td>
							<td class="{cell} {toneOf(income.sales)}">{signed(income.sales)}</td>
							<td class="{cell} text-muted">{signed(priorIncome.sales)}</td>
						</tr>
						<tr class="border-t border-line">
							<td class="py-1">Value change of the holdings</td>
							<td class="{cell} {toneOf(valueChange)}">{signed(valueChange)}</td>
							<td class="{cell} text-muted">{signed(priorValueChange)}</td>
						</tr>
						<tr class="border-t border-line">
							<td class="py-1">Fees and taxes on sales</td>
							<td class={cell}>{signed(-costs)}</td>
							<td class="{cell} text-muted">{signed(-priorCosts)}</td>
						</tr>
						{#if other || priorOther}
							<tr class="border-t border-line text-muted">
								<td class="py-1">Refunds and other</td>
								<td class={cell}>{signed(other)}</td>
								<td class={cell}>{signed(priorOther)}</td>
							</tr>
						{/if}
						<tr class="border-t border-line font-semibold">
							<td class="py-1">Earned{income.rentTax ? ', after tax assumed on rent' : ''}</td>
							<td class="{cell} {toneOf(earnedNet)}">{signed(earnedNet)}</td>
							<td class="{cell} text-muted">{signed(priorEarnedNet)}</td>
						</tr>
						<tr class="text-xs text-muted">
							<td class="py-1">taxes already withheld on dividends and interest</td>
							<td class={cell}>{plain(ledger.withheld)}</td>
							<td class={cell}>{plain(priorLedger.withheld)}</td>
						</tr>
						{#if income.rentTax || priorIncome.rentTax}
							<tr class="text-xs text-muted">
								<td class="py-1">income tax on the rent still due, taken off above; received {signed(income.rent)}</td>
								<td class={cell}>{plain(income.rentTax)}</td>
								<td class={cell}>{plain(priorIncome.rentTax)}</td>
							</tr>
						{/if}
					</tbody>
				</table>
			</Panel>

			<Panel title="Where the net worth went">
				<table class="num w-full text-[13px]">
					<thead>
						<tr class="text-xs text-muted">
							<th class="pb-1 text-left font-medium"></th>
							<th class="pb-1 text-right font-medium">{year}</th>
							<th class="pb-1 text-right font-medium">{prior}</th>
						</tr>
					</thead>
					<tbody>
						<tr class="border-t border-line">
							<td class="py-1">On 1 January</td>
							<td class={cell}>{plain(start.netWorth.amount)}</td>
							<td class="{cell} text-muted">{plain(priorStart.netWorth.amount)}</td>
						</tr>
						<tr class="border-t border-line">
							<td class="py-1">Put in from outside</td>
							<td class={cell}>{signed(putIn)}</td>
							<td class="{cell} text-muted">{signed(priorPutIn)}</td>
						</tr>
						<tr class="border-t border-line">
							<td class="py-1">Earned{income.rentTax ? ', before the tax due on rent' : ''}</td>
							<td class="{cell} {toneOf(earned)}">{signed(earned)}</td>
							<td class="{cell} text-muted">{signed(priorEarned)}</td>
						</tr>
						<tr class="border-t border-line font-semibold">
							<td class="py-1">{data.current ? 'Today' : 'On 31 December'}</td>
							<td class={cell}>{plain(end.netWorth.amount)}</td>
							<td class="{cell} text-muted">{plain(start.netWorth.amount)}</td>
						</tr>
					</tbody>
				</table>
				{#if end.estimated.amount}
					<p class="mt-1 text-xs text-muted">Includes {plain(end.estimated.amount)} on estimated accounts.</p>
				{/if}
				{#if winners.length || losers.length}
					<h3 class="mt-3 mb-1 text-xs font-medium text-muted">What moved it</h3>
					<ul class="num text-[13px]">
						{#each [...winners, ...losers] as m (m.asset.id)}
							{@const parts = [
								{ label: 'value change', amount: m.returns.valueChange.amount },
								{ label: 'sold', amount: m.returns.realized.amount },
								{ label: 'payouts', amount: m.returns.income.amount },
								{ label: 'costs', amount: -m.returns.costs.amount }
							].filter((p) => p.amount)}
							<li class="flex items-center justify-between gap-3 border-t border-line py-1">
								<span class="min-w-0">
									<span class="block truncate">{m.asset.displayName}</span>
									<span class="block truncate text-xs text-muted">{parts.map((p) => `${signed(p.amount)} ${p.label}`).join(' · ')}</span>
								</span>
								<span class="whitespace-nowrap {toneOf(m.returns.total.amount)}">{signed(m.returns.total.amount)}</span>
							</li>
						{/each}
					</ul>
				{/if}
			</Panel>

		</div>

		<Panel title="Depots and accounts">
			{#if depots.length || accounts.length}
				<table class="num w-full text-[13px]">
					<thead>
						<tr class="text-xs text-muted">
							<th class="pb-1 text-left font-medium">Portfolio</th>
							<th class="pb-1 text-right font-medium">Sales</th>
							<th class="pb-1 text-right font-medium">Payouts</th>
							<th class="pb-1 text-right font-medium">Costs</th>
							<th class="pb-1 text-right font-medium">Value change</th>
							<th class="pb-1 text-right font-medium">Earned {year}</th>
							<th class="pb-1 text-right font-medium">Return</th>
							<th class="pb-1 text-right font-medium">Earned {prior}</th>
						</tr>
					</thead>
					<tbody>
						{#each depots as d (d.id)}
							<tr class="border-t border-line">
								<td class="py-1"><a href="/portfolios/{d.id}" class="hover:underline">{d.name}</a></td>
								<td class={cell}>{d.now ? signed(d.now.realized.amount) : '—'}</td>
								<td class={cell}>{d.now ? signed(d.now.income.amount) : '—'}</td>
								<td class={cell}>{d.now ? signed(-d.now.costs.amount) : '—'}</td>
								<td class={cell}>{d.now ? signed(d.now.valueChange.amount) : '—'}</td>
								<td class="{cell} font-semibold {d.now ? toneOf(d.now.total.amount) : ''}">{d.now ? signed(d.now.total.amount) : '—'}</td>
								<td class={cell}>{d.now ? formatPercent(d.now.timeWeightedReturn) : '—'}</td>
								<td class="{cell} text-muted">{d.before ? signed(d.before.total.amount) : '—'}</td>
							</tr>
						{/each}
						{#if accounts.length}
							<tr class="border-t border-line">
								<td class="py-1">Cash accounts</td>
								<td class={cell}>—</td>
								<td class={cell}>{signed(accountsRow.received)}</td>
								<td class={cell}>{accountsRow.costs ? signed(accountsRow.costs) : '—'}</td>
								<td class={cell}>—</td>
								<td class="{cell} font-semibold {toneOf(accountsRow.total)}">{signed(accountsRow.total)}</td>
								<td class={cell}>—</td>
								<td class="{cell} text-muted">{signed(accountsRow.before)}</td>
							</tr>
						{/if}
						{#if depots.length + (accounts.length ? 1 : 0) > 1}
							<tr class="border-t border-line font-semibold">
								<td class="py-1">All together</td>
								<td colspan="4"></td>
								<td class="{cell} {toneOf(everything)}">{signed(everything)}</td>
								<td></td>
								<td class="{cell} text-muted">{signed(priorEverything)}</td>
							</tr>
						{/if}
					</tbody>
				</table>
				<p class="mt-1 text-xs text-muted print:hidden">
					Sales are the profit or loss of completed sales before costs; payouts are gross, the accounts' interest net of
					taxes; value change is how the open positions moved net of what was bought and sold. Return is time-weighted.
				</p>
			{:else}
				<p class="text-sm text-muted">No depot had a transaction in {year}.</p>
			{/if}
		</Panel>

		<div class="grid gap-5 lg:grid-cols-2 print:grid-cols-2 print:gap-3">
			<Panel title="Holdings {endLabel}">
				{#if holdings.length}
					<table class="num w-full text-[13px]">
						<thead>
							<tr class="text-xs text-muted">
								<th class="w-1/2 pb-1 text-left font-medium">Security</th>
								<th class="pb-1 text-right font-medium print:hidden">Units</th>
								<th class="pb-1 text-right font-medium">Value</th>
								<th class="pb-1 text-right font-medium">Share</th>
							</tr>
						</thead>
						<tbody>
							{#each holdings as h (h.asset.id)}
								<tr class="border-t border-line">
									<td class="max-w-0 py-1">
										<span class="block truncate" title={h.asset.displayName}>{h.asset.displayName}</span>
									</td>
									<td class="{cell} print:hidden">{h.units.toLocaleString('de-DE', { maximumFractionDigits: 4 })}</td>
									<td class={cell}>{plain(h.value.amount)}</td>
									<td class="{cell} text-muted">{(h.share * 100).toFixed(1)}%</td>
								</tr>
							{/each}
						</tbody>
					</table>
				{:else}
					<p class="text-sm text-muted">Nothing held {endLabel}.</p>
				{/if}
			</Panel>

			<Panel title="Accounts">
				{#if accounts.length}
					<table class="num w-full text-[13px]">
						<thead>
							<tr class="text-xs text-muted">
								<th class="w-2/5 pb-1 text-left font-medium">Account</th>
								<th class="pb-1 text-right font-medium">1 Jan</th>
								<th class="pb-1 text-right font-medium">{data.current ? 'Today' : '31 Dec'}</th>
								<th class="pb-1 text-right font-medium">Interest</th>
								<th class="pb-1 text-right font-medium print:hidden">{prior}</th>
							</tr>
						</thead>
						<tbody>
							{#each accounts as a (a.id)}
								<tr class="border-t border-line">
									<td class="max-w-0 py-1">
										<a href="/cash-accounts/{a.id}" class="block truncate hover:underline" title={a.name}>{a.name}{a.estimated ? ' (estimated)' : ''}</a>
									</td>
									<td class={cell}>{a.estimated ? '—' : plain(a.start)}</td>
									<td class="{cell} font-semibold">{a.estimated ? '—' : plain(a.end)}</td>
									<td class="{cell} {toneOf(a.interest)}">{signed(a.interest)}</td>
									<td class="{cell} text-muted print:hidden">{signed(a.priorInterest)}</td>
								</tr>
							{/each}
						</tbody>
					</table>
					<p class="mt-1 text-xs text-muted print:hidden">Interest is net of taxes. An estimated account has no ledger balance.</p>
				{:else}
					<p class="text-sm text-muted">No account had a movement in {year}.</p>
				{/if}
			</Panel>
		</div>

		<p class="hidden text-xs text-muted print:block">
			Money Gopher · {formatDate(new Date())} · figures from the documents imported; ≈ marks a forecast from the schedules.
		</p>
	</div>
</div>
