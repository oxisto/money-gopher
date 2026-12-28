<script lang="ts">
	import Button from '#lib/components/ui/Button.svelte';
	import ErrorNote from '#lib/components/ui/ErrorNote.svelte';
	import Panel from '#lib/components/ui/Panel.svelte';
	import StatStrip from '#lib/components/ui/StatStrip.svelte';
	import { formatMoney, formatMoneyCompact, parseAmount } from '#lib/format.js';
	import { graphql, mutate, query } from '#lib/graphql/client.js';

	// A loan's repayment: what of each instalment went to interest and what
	// reduced the debt so far, from the bookings, and — given the contract's
	// terms — how the debt goes on: to the payoff of an annuity, or to the
	// day an endfällig loan falls due.

	let { accountID, currency }: { accountID: string; currency: string } = $props();

	const Repayment = graphql(`
		query LoanRepayment($id: ID!, $extra: Int, $extraMonth: Int) {
			cashAccount(id: $id) {
				loanTerms { type rate payment { amount currency } until }
				repayment(extraPerYear: $extra, extraMonth: $extraMonth) {
					months { month paid { amount } interest { amount } fees { amount } repayment { amount } extra { amount } payout { amount } debt { amount } }
					forecast { month paid { amount } interest { amount } repayment { amount } extra { amount } debt { amount } }
					impliedRate
					debtAtUntil { amount currency }
					payoffMonth
					neverPaidOff
					repaid { amount }
					interestPaid { amount }
					forecastInterest { amount }
					baselinePayoffMonth
					baselineInterest { amount }
				}
			}
		}
	`);
	const SetTerms = graphql(`
		mutation SetLoanTerms($id: ID!, $terms: LoanTermsInput) {
			setLoanTerms(accountID: $id, terms: $terms) { id }
		}
	`);

	// "What if": a Sondertilgung every year, for the forecast only.
	let whatIf = $state('');
	let whatIfMonth = $state(12);
	const whatIfAmount = $derived.by(() => {
		const a = parseAmount(whatIf);
		return a && a > 0 ? a : null;
	});

	type Data = Awaited<ReturnType<typeof load>>;
	async function load() {
		return (await query(Repayment, { id: accountID, extra: whatIfAmount, extraMonth: whatIfMonth })).cashAccount;
	}

	let data = $state<Data | null>(null);
	let loadError = $state<string | null>(null);
	async function refresh() {
		try {
			data = await load();
			loadError = null;
		} catch (e) {
			loadError = e instanceof Error ? e.message : String(e);
		}
	}
	$effect(() => {
		void accountID;
		void whatIfAmount;
		void whatIfMonth;
		refresh();
	});

	const money = (amount: number) => formatMoney({ amount, currency });
	const monthFmt = new Intl.DateTimeFormat(undefined, { month: 'short', year: 'numeric' });
	const month = (t: Date | string) => monthFmt.format(new Date(t));

	// The terms form.
	let editing = $state(false);
	let type = $state<'ANNUITY' | 'INTEREST_ONLY'>('ANNUITY');
	let rate = $state('');
	let payment = $state('');
	let until = $state('');
	let saving = $state(false);
	let error = $state<string | null>(null);

	function edit() {
		const t = data?.loanTerms;
		type = (t?.type as typeof type) ?? 'ANNUITY';
		rate = t ? String(Number(t.rate)) : '';
		payment = t?.payment ? (t.payment.amount / 100).toFixed(2).replace('.', ',') : '';
		until = t?.until ? new Date(t.until).toISOString().slice(0, 10) : '';
		error = null;
		editing = true;
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		const r = rate.trim().replace(',', '.');
		const p = type === 'ANNUITY' ? parseAmount(payment) : null;
		if (!/^\d+(\.\d+)?$/.test(r)) {
			error = 'The rate is a yearly percentage, e.g. 3.65.';
			return;
		}
		if (type === 'ANNUITY' && (p === null || p <= 0)) {
			error = 'An annuity needs its monthly instalment.';
			return;
		}
		saving = true;
		const result = await mutate(SetTerms, {
			id: accountID,
			terms: {
				type,
				rate: r,
				payment: type === 'ANNUITY' ? p : null,
				until: until ? new Date(`${until}T00:00:00Z`) : null
			}
		});
		saving = false;
		error = result.error;
		if (!result.error) {
			editing = false;
			await refresh();
		}
	}

	async function clear() {
		const result = await mutate(SetTerms, { id: accountID, terms: null });
		error = result.error;
		if (!result.error) {
			editing = false;
			await refresh();
		}
	}

	// The figures.
	const rep = $derived(data?.repayment ?? null);
	const terms = $derived(data?.loanTerms ?? null);
	const last = $derived.by(() => {
		const ms = rep?.months ?? [];
		// The last month that was paid into: a month with only a payout or
		// the closing's interest says little about the split.
		for (let i = ms.length - 1; i >= 0; i--) if (ms[i].paid.amount > 0) return ms[i];
		return null;
	});
	const thisYear = new Date().getFullYear();
	const extraThisYear = $derived(
		(rep?.months ?? []).filter((m) => new Date(m.month).getUTCFullYear() === thisYear).reduce((n, m) => n + m.extra.amount, 0)
	);
	const extraTotal = $derived((rep?.months ?? []).reduce((n, m) => n + m.extra.amount, 0));
	const stats = $derived.by(() => {
		if (!rep) return [];
		const out: { label: string; value: string; sub?: string; tone?: string }[] = [];
		out.push({
			label: 'Repaid so far',
			value: money(rep.repaid.amount),
			sub: `${money(rep.interestPaid.amount)} interest paid`
		});
		if (terms?.type === 'ANNUITY' || extraTotal > 0) {
			out.push({
				label: `Sondertilgungen ${thisYear}`,
				value: money(extraThisYear),
				sub: `${money(extraTotal)} in all`
			});
		}
		if (last) {
			out.push({
				label: `Principal in ${month(last.month)}`,
				value: money(last.repayment.amount - last.extra.amount),
				sub: `of ${money(last.paid.amount - last.extra.amount)} instalment · ${money(last.interest.amount)} interest`,
				tone: last.repayment.amount - last.extra.amount < 0 ? 'text-neg' : undefined
			});
		}
		if (terms) {
			const implied = rep.impliedRate;
			out.push({
				label: 'Rate',
				value: `${Number(terms.rate).toLocaleString(undefined, { maximumFractionDigits: 3 })} %`,
				sub:
					implied != null
						? `the interest booked implies ${implied.toLocaleString(undefined, { maximumFractionDigits: 2 })} %`
						: undefined
			});
		} else if (rep.impliedRate != null) {
			out.push({
				label: 'Rate implied by the interest',
				value: `${rep.impliedRate.toLocaleString(undefined, { maximumFractionDigits: 2 })} %`
			});
		}
		if (terms?.until && rep.debtAtUntil) {
			out.push({
				label: terms.type === 'INTEREST_ONLY' ? `Due ${month(terms.until)}` : `Owed when the fixed rate ends`,
				value: money(rep.debtAtUntil.amount),
				sub: terms.type === 'INTEREST_ONLY' ? 'repaid in one sum' : month(terms.until)
			});
		}
		if (terms?.type === 'ANNUITY') {
			if (rep.neverPaidOff) {
				out.push({ label: 'Paid off', value: 'never', sub: 'the instalment does not cover the interest', tone: 'text-neg' });
			} else if (rep.baselinePayoffMonth && rep.baselineInterest) {
				out.push({
					label: 'Paid off, with the Sondertilgung',
					value: rep.payoffMonth ? month(rep.payoffMonth) : '—',
					sub: `instead of ${month(rep.baselinePayoffMonth)} · ${money(rep.baselineInterest.amount - rep.forecastInterest.amount)} less interest`,
					tone: 'text-pos'
				});
			} else {
				out.push({ label: 'Paid off', value: rep.payoffMonth ? month(rep.payoffMonth) : '—', sub: 'at these terms, without Sondertilgungen' });
			}
		}
		return out;
	});

	// The chart: the debt, the months so far solid, the forecast dashed.
	const W = 1000;
	const H = 220;
	const PAD = 10;
	const points = $derived([
		...(rep?.months ?? []).map((m) => ({ t: new Date(m.month), debt: m.debt.amount, m, forecast: false })),
		...(rep?.forecast ?? []).map((m) => ({ t: new Date(m.month), debt: m.debt.amount, m, forecast: true }))
	]);
	const hi = $derived(Math.max(1, ...points.map((p) => p.debt)) * 1.06);
	const x = (i: number) => (points.length < 2 ? 0 : (i / (points.length - 1)) * W);
	const y = (v: number) => PAD + (1 - Math.max(0, v) / hi) * (H - 2 * PAD);
	const pathOf = (from: number, to: number) =>
		points
			.slice(from, to)
			.map((p, k) => `${k ? 'L' : 'M'}${x(from + k).toFixed(1)},${y(p.debt).toFixed(1)}`)
			.join(' ');
	const actualCount = $derived(rep?.months.length ?? 0);
	const actualPath = $derived(pathOf(0, actualCount));
	const forecastPath = $derived(actualCount > 0 && points.length > actualCount ? pathOf(actualCount - 1, points.length) : '');
	const untilIndex = $derived.by(() => {
		if (!terms?.until) return -1;
		const u = new Date(terms.until);
		return points.findIndex((p) => p.t.getUTCFullYear() === u.getUTCFullYear() && p.t.getUTCMonth() === u.getUTCMonth());
	});
	let hover = $state<number | null>(null);
	function track(event: PointerEvent) {
		const rect = (event.currentTarget as HTMLElement).getBoundingClientRect();
		const f = Math.min(1, Math.max(0, (event.clientX - rect.left) / rect.width));
		hover = Math.round(f * (points.length - 1));
	}
	const hovered = $derived(hover === null ? null : points[hover]);
	const xLabels = $derived(
		points.length < 2 ? [] : [0, 0.25, 0.5, 0.75, 1].map((f) => month(points[Math.round(f * (points.length - 1))].t))
	);

	// The table: the last twelve months, then the forecast by year.
	const recent = $derived((rep?.months ?? []).slice(-12).reverse());
	const years = $derived.by(() => {
		const by = new Map<number, { year: number; paid: number; interest: number; repayment: number; extra: number; debt: number }>();
		for (const m of rep?.forecast ?? []) {
			const year = new Date(m.month).getUTCFullYear();
			const row = by.get(year) ?? { year, paid: 0, interest: 0, repayment: 0, extra: 0, debt: 0 };
			row.paid += m.paid.amount - m.extra.amount;
			row.interest += m.interest.amount;
			row.repayment += m.repayment.amount - m.extra.amount;
			row.extra += m.extra.amount;
			row.debt = m.debt.amount;
			by.set(year, row);
		}
		return [...by.values()];
	});
</script>

<div class="flex flex-col gap-6">
	<ErrorNote message={loadError} />

	{#if rep}
		{#if stats.length}<StatStrip {stats} />{/if}

		<Panel title="Terms">
			{#snippet aside()}
				{#if !editing}
					<button class="text-xs text-accent-fg hover:underline" onclick={edit}>{terms ? 'Edit' : '+ Add'}</button>
				{/if}
			{/snippet}
			{#if editing}
				<form class="flex flex-col gap-3" onsubmit={save}>
					<div class="flex flex-wrap gap-4">
						<label class="flex flex-col gap-1 text-[13px]">
							<span class="text-muted">Repaid</span>
							<select bind:value={type} class="h-9 min-w-44 px-2">
								<option value="ANNUITY">Annuity (fixed instalment)</option>
								<option value="INTEREST_ONLY">Interest only (endfällig)</option>
							</select>
						</label>
						<label class="flex flex-col gap-1 text-[13px]">
							<span class="text-muted">Rate (Sollzins) % p.a.</span>
							<input bind:value={rate} inputmode="decimal" placeholder="3.65" class="num h-9 w-28 px-3" required />
						</label>
						{#if type === 'ANNUITY'}
							<label class="flex flex-col gap-1 text-[13px]">
								<span class="text-muted">Monthly instalment ({currency})</span>
								<input bind:value={payment} inputmode="decimal" placeholder="1.250,00" class="num h-9 w-36 px-3" required />
							</label>
						{/if}
						<label class="flex flex-col gap-1 text-[13px]">
							<span class="text-muted">{type === 'ANNUITY' ? 'Fixed rate until' : 'Falls due on'}</span>
							<input type="date" bind:value={until} class="h-9 px-2" required={type === 'INTEREST_ONLY'} />
						</label>
					</div>
					<div class="flex flex-wrap gap-2">
						<Button type="submit" disabled={saving}>{saving ? 'Saving…' : 'Save'}</Button>
						<Button variant="secondary" onclick={() => (editing = false)}>Cancel</Button>
						{#if terms}<Button variant="secondary" onclick={clear}>Remove terms</Button>{/if}
					</div>
					<ErrorNote message={error} />
				</form>
			{:else if terms}
				<p class="text-sm">
					{terms.type === 'ANNUITY' ? 'Annuity' : 'Interest only (endfällig)'} at
					<span class="num">{Number(terms.rate).toLocaleString(undefined, { maximumFractionDigits: 3 })} %</span>
					{#if terms.payment}· <span class="num">{formatMoney(terms.payment)}</span> a month{/if}
					{#if terms.until}· {terms.type === 'ANNUITY' ? 'fixed until' : 'due'} {month(terms.until)}{/if}
				</p>
			{:else}
				<p class="text-sm text-muted">
					Add the contract's rate and instalment, and the months ahead are forecast: what is still owed when the
					fixed rate ends, and when the loan is paid off. The months so far come from the bookings either way.
				</p>
			{/if}
		</Panel>

		{#if points.length > 1}
			<Panel title="Owed">
				<div class="flex flex-col gap-2">
					<div
						class="relative h-[220px] touch-none"
						role="img"
						aria-label="The debt over time: so far from the bookings, then as forecast"
						onpointermove={track}
						onpointerleave={() => (hover = null)}
					>
						<svg viewBox="0 0 {W} {H}" preserveAspectRatio="none" class="block h-full w-full" aria-hidden="true">
							{#each [PAD, H / 2, H - PAD] as gy (gy)}
								<line x1="0" x2={W} y1={gy} y2={gy} class="stroke-line" vector-effect="non-scaling-stroke" />
							{/each}
							{#if untilIndex >= 0}
								<line x1={x(untilIndex)} x2={x(untilIndex)} y1="0" y2={H} class="stroke-line-strong" stroke-dasharray="2 3" vector-effect="non-scaling-stroke" />
							{/if}
							{#if actualPath}<path d="{actualPath} L{x(actualCount - 1)},{H} L0,{H} Z" class="fill-accent-soft" />{/if}
							{#if forecastPath}
								<path d={forecastPath} fill="none" class="stroke-accent" stroke-width="2" stroke-dasharray="5 4" vector-effect="non-scaling-stroke" />
							{/if}
							{#if actualPath}<path d={actualPath} fill="none" class="stroke-accent" stroke-width="2" vector-effect="non-scaling-stroke" />{/if}
						</svg>
						<div class="num pointer-events-none absolute inset-y-0 right-0 flex flex-col justify-between text-[11px] text-muted">
							{#each [hi, hi / 2, 0] as v, i (i)}
								<span class="bg-surface pl-1">{formatMoneyCompact({ amount: v, currency })}</span>
							{/each}
						</div>
						{#if hovered && hover !== null}
							{@const left = (x(hover) / W) * 100}
							<div class="pointer-events-none absolute inset-y-0 w-px bg-line-strong" style="left: {left}%"></div>
							<div
								class="pointer-events-none absolute size-2.5 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-surface bg-accent"
								style="left: {left}%; top: {(y(hovered.debt) / H) * 100}%"
							></div>
							<div
								class="num pointer-events-none absolute top-2 z-10 w-56 rounded-lg border border-line bg-surface px-3 py-2 text-xs shadow-lg"
								style={left > 60 ? `right: ${100 - left + 1.5}%` : `left: ${left + 1.5}%`}
							>
								<div class="mb-1 font-medium">{month(hovered.t)}{hovered.forecast ? ' · forecast' : ''}</div>
								<div class="flex justify-between gap-3"><span class="text-muted">Owed</span>{money(hovered.debt)}</div>
								<div class="flex justify-between gap-3"><span class="text-muted">Instalment</span>{money(hovered.m.paid.amount - hovered.m.extra.amount)}</div>
								<div class="flex justify-between gap-3"><span class="text-muted">Interest</span>{money(hovered.m.interest.amount)}</div>
								<div class="flex justify-between gap-3"><span class="text-muted">Principal</span>{money(hovered.m.repayment.amount - hovered.m.extra.amount)}</div>
								{#if hovered.m.extra.amount}
									<div class="flex justify-between gap-3"><span class="text-muted">Sondertilgung</span>{money(hovered.m.extra.amount)}</div>
								{/if}
							</div>
						{/if}
					</div>
					<div class="flex justify-between text-[11px] text-muted">
						{#each xLabels as label, i (i)}<span>{label}</span>{/each}
					</div>
					<div class="flex flex-wrap gap-4 text-xs text-muted">
						<span class="flex items-center gap-1.5"><span class="h-0.5 w-3.5 bg-accent"></span>Owed, from the bookings</span>
						{#if forecastPath}
							<span class="flex items-center gap-1.5"><span class="w-3.5 border-t-2 border-dashed border-accent"></span>Forecast at the terms</span>
						{/if}
						{#if untilIndex >= 0}
							<span class="flex items-center gap-1.5"><span class="h-3 border-l border-dashed border-line-strong"></span>{terms?.type === 'INTEREST_ONLY' ? 'Due' : 'Fixed rate ends'}</span>
						{/if}
					</div>
				</div>
			</Panel>
		{/if}

		{#if recent.length}
			<Panel title="Months so far">
				<table class="num w-full text-[13px]">
					<thead class="text-left text-xs text-muted">
						<tr><th class="py-1.5 font-normal">Month</th><th class="text-right font-normal">Instalment</th><th class="text-right font-normal">Interest</th><th class="text-right font-normal">Principal</th><th class="text-right font-normal">Sondertilgung</th><th class="text-right font-normal">Owed</th></tr>
					</thead>
					<tbody class="divide-y divide-line">
						{#each recent as m (m.month)}
							<tr>
								<td class="py-1.5">{month(m.month)}{#if m.payout.amount}<span class="ml-1.5 text-xs text-muted">paid out {money(m.payout.amount)}</span>{/if}</td>
								<td class="text-right">{money(m.paid.amount - m.extra.amount)}</td>
								<td class="text-right text-muted">{money(m.interest.amount + m.fees.amount)}</td>
								<td class="text-right {m.repayment.amount - m.extra.amount < 0 ? 'text-neg' : ''}">{money(m.repayment.amount - m.extra.amount)}</td>
								<td class="text-right">{m.extra.amount ? money(m.extra.amount) : ''}</td>
								<td class="text-right">{money(m.debt.amount)}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</Panel>
		{/if}

		{#if terms?.type === 'ANNUITY'}
			<Panel title="What if">
				<div class="flex flex-wrap items-end gap-3 text-[13px]">
					<label class="flex flex-col gap-1">
						<span class="text-muted">A Sondertilgung every year ({currency})</span>
						<input bind:value={whatIf} inputmode="decimal" placeholder="10.000,00" class="num h-9 w-40 px-3" />
					</label>
					<label class="flex flex-col gap-1">
						<span class="text-muted">in</span>
						<select bind:value={whatIfMonth} class="h-9 px-2">
							{#each Array.from({ length: 12 }, (_, i) => i + 1) as m (m)}
								<option value={m}>{new Intl.DateTimeFormat(undefined, { month: 'long' }).format(new Date(2000, m - 1, 1))}</option>
							{/each}
						</select>
					</label>
					{#if whatIfAmount}<Button variant="secondary" onclick={() => (whatIf = '')}>Clear</Button>{/if}
				</div>
				<p class="mt-2 text-xs text-muted">Only for the forecast below: nothing is booked or planned.</p>
			</Panel>
		{/if}

		{#if years.length}
			<Panel title="Ahead, by year">
				<table class="num w-full text-[13px]">
					<thead class="text-left text-xs text-muted">
						<tr><th class="py-1.5 font-normal">Year</th><th class="text-right font-normal">Instalments</th><th class="text-right font-normal">Interest</th><th class="text-right font-normal">Principal</th>{#if whatIfAmount}<th class="text-right font-normal">Sondertilgung</th>{/if}<th class="text-right font-normal">Owed at its end</th></tr>
					</thead>
					<tbody class="divide-y divide-line">
						{#each years as y (y.year)}
							<tr>
								<td class="py-1.5">{y.year}</td>
								<td class="text-right">{money(y.paid)}</td>
								<td class="text-right text-muted">{money(y.interest)}</td>
								<td class="text-right">{money(y.repayment)}</td>
								{#if whatIfAmount}<td class="text-right">{y.extra ? money(y.extra) : ''}</td>{/if}
								<td class="text-right">{money(y.debt)}</td>
							</tr>
						{/each}
					</tbody>
				</table>
				{#if terms?.type === 'INTEREST_ONLY' && rep.debtAtUntil}
					<p class="mt-2 text-xs text-muted">Falls due in one sum: {formatMoney(rep.debtAtUntil)}.</p>
				{/if}
			</Panel>
		{/if}
	{/if}
</div>
