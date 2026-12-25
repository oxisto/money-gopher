<script lang="ts">
	import Icon from '#lib/components/ui/Icon.svelte';
	import Panel from '#lib/components/ui/Panel.svelte';
	import Segmented from '#lib/components/ui/Segmented.svelte';
	import StatStrip from '#lib/components/ui/StatStrip.svelte';
	import { goto } from '$app/navigation';
	import { navigating } from '$app/state';
	import { describeTransaction } from '#lib/describe.js';
	import { formatDate, formatMoney, formatSignedMoney, toneOf } from '#lib/format.js';
	import type { PageProps } from './$types';

	let { data }: PageProps = $props();

	const currentYear = new Date().getFullYear();
	const years = Array.from({ length: 5 }, (_, i) => String(currentYear - i));
	// The year lives in the URL (?year=2025); +page.ts loads it.
	let year = $derived(String(data.year));

	function loadYear(value: string) {
		goto(`?year=${value}`, { reset: false, replace: true });
	}

	const g = $derived(data.gains);
	const entries = $derived(g.entries);
	const money = (amount: number) => ({ amount, currency: g.currency });

	// What the schedules still expect to pay out before the year ends:
	// a forecast, kept apart from what is realized.
	const expected = $derived(data.expected);
	// Rent is a dividend on a property, kept apart from the dividends.
	const isRentFlow = (f: (typeof expected)[number]) => f.schedule.asset?.kind === 'PROPERTY';
	const isRent = (e: (typeof entries)[number]) => e.type === 'DIVIDEND' && e.asset?.kind === 'PROPERTY';
	const expectedOf = (pred: (f: (typeof expected)[number]) => boolean) =>
		expected.filter(pred).reduce((s, f) => s + f.amount.amount, 0);
	const expectedDividends = $derived(expectedOf((f) => f.schedule.type === 'DIVIDEND' && !isRentFlow(f)));
	const expectedInterest = $derived(expectedOf((f) => f.schedule.type === 'INTEREST'));
	const expectedRent = $derived(expectedOf((f) => f.schedule.type === 'DIVIDEND' && isRentFlow(f)));
	const expectedTotal = $derived(expectedDividends + expectedInterest + expectedRent);
	const plus = (amount: number) => (amount ? `+${formatMoney(money(amount))} expected` : undefined);

	const stats = $derived([
		{ label: 'Dividends', value: formatSignedMoney(g.dividends), sub: plus(expectedDividends), tone: toneOf(g.dividends.amount) },
		{ label: 'Interest', value: formatSignedMoney(g.interest), sub: plus(expectedInterest), tone: toneOf(g.interest.amount) },
		...(g.rent.amount || expectedRent
			? [
					{
						label: g.rentTax.amount ? `Rent after ${Math.round((g.rentTax.amount / g.rent.amount) * 100)}% income tax assumed` : 'Rent',
						value: formatSignedMoney(money(g.rent.amount - g.rentTax.amount)),
						sub: g.rentTax.amount
							? `${formatSignedMoney(g.rent)} received${expectedRent ? ` · +${formatMoney(money(expectedRent))} expected` : ''}`
							: (plus(expectedRent) ?? 'before income tax'),
						tone: toneOf(g.rent.amount - g.rentTax.amount)
					}
				]
			: []),
		{
			label: 'Sales',
			value: formatSignedMoney(g.tradingGains),
			sub: 'profit/loss of completed sales',
			tone: toneOf(g.tradingGains.amount)
		},
		{
			label: `Realized in ${year}`,
			value: formatSignedMoney(money(g.total.amount - g.rentTax.amount)),
			sub: [
				g.rentTax.amount ? `after the income tax assumed on rent` : `what was paid out and sold`,
				expectedTotal ? `${formatSignedMoney(money(g.total.amount - g.rentTax.amount + expectedTotal))} with forecast` : ''
			]
				.filter(Boolean)
				.join(' · '),
			tone: toneOf(g.total.amount - g.rentTax.amount)
		}
	]);

	// Dividends, interest, rent and the sales' gains per month, stacked;
	// a month's losses from sales hang below the baseline on their own
	// scale, so that a bad sale does not flatten the payouts.
	const months = $derived.by(() => {
		const rows = Array.from({ length: 12 }, () => ({ dividends: 0, interest: 0, rent: 0, expected: 0, gains: 0, losses: 0 }));
		for (const e of entries) {
			const m = e.time.getMonth();
			if (isRent(e)) rows[m].rent += e.amount.amount;
			else if (e.type === 'DIVIDEND') rows[m].dividends += e.amount.amount;
			if (e.type === 'INTEREST') rows[m].interest += e.amount.amount;
			if (e.type === 'SELL') {
				if (e.amount.amount >= 0) rows[m].gains += e.amount.amount;
				else rows[m].losses += -e.amount.amount;
			}
		}
		for (const f of expected) rows[f.date.getMonth()].expected += f.amount.amount;
		const max = Math.max(...rows.map((r) => r.dividends + r.interest + r.rent + r.expected + r.gains), 1);
		const maxLoss = Math.max(...rows.map((r) => r.losses), 0);
		const label = new Intl.DateTimeFormat(undefined, { month: 'short' });
		const long = new Intl.DateTimeFormat(undefined, { month: 'long' });
		return rows.map((r, i) => ({
			label: label.format(new Date(2000, i, 1)),
			name: long.format(new Date(2000, i, 1)),
			title:
				`${long.format(new Date(2000, i, 1))}: ${formatMoney(money(r.dividends))} dividends, ${formatMoney(money(r.interest))} interest` +
				(r.rent ? `, ${formatMoney(money(r.rent))} rent` : '') +
				(r.expected ? `, ${formatMoney(money(r.expected))} expected` : ''),
			// The pieces, for the tooltip; only those that are there.
			pieces: [
				{ label: 'Dividends', amount: r.dividends, color: 'bg-accent' },
				{ label: 'Interest', amount: r.interest, color: 'bg-accent/45' },
				{ label: 'Rent', amount: r.rent, color: 'bg-accent/25' },
				{ label: 'Sales', amount: r.gains, color: 'bg-pos/70' },
				{ label: 'Losses', amount: -r.losses, color: 'bg-neg/70' },
				{ label: 'Expected', amount: r.expected, color: 'border border-dashed border-accent/60 bg-accent/15' }
			].filter((p) => p.amount),
			total: r.dividends + r.interest + r.rent + r.expected + r.gains - r.losses,
			dividends: (r.dividends / max) * 100,
			interest: (r.interest / max) * 100,
			rent: (r.rent / max) * 100,
			gains: (r.gains / max) * 100,
			expected: (r.expected / max) * 100,
			loss: maxLoss ? (r.losses / maxLoss) * 100 : 0
		}));
	});
	// The share of the chart's height the losses take: as much as the
	// worst month needs on the payouts' scale, up to a third.
	const lossSpace = $derived.by(() => {
		const maxLoss = Math.max(...months.map((m) => m.loss), 0);
		if (!maxLoss) return 0;
		const worst = Math.max(...entries.filter((e) => e.type === 'SELL').map((e) => -e.amount.amount), 0);
		const top = Math.max(...entries.filter((e) => e.type !== 'SELL').map((e) => e.amount.amount), 1);
		return Math.min(worst / (worst + top * 3), 1 / 3);
	});

	// The month under the pointer or the keyboard gets a card with its
	// sums; a click pins a month, and the side panel lists its payouts
	// until it is clicked again, with the top payers in between.
	let hovered = $state<number | null>(null);
	let selected = $state<number | null>(null);
	const monthRows = $derived.by(() => {
		if (selected === null) return null;
		const m = selected;
		const paid = entries
			.filter((e) => e.time.getMonth() === m && e.type !== 'SELL')
			.map((e) => ({ key: e.id, name: e.asset?.displayName ?? (e.cashAccount?.displayName ?? 'Interest'), amount: e.amount.amount, expected: false, time: e.time }));
		const due = expected
			.filter((f) => f.date.getMonth() === m)
			.map((f) => ({ key: f.schedule.id + f.date.toISOString(), name: f.schedule.displayName, amount: f.amount.amount, expected: true, time: f.date }));
		const rows = [...paid, ...due].sort((a, b) => a.time.getTime() - b.time.getTime());
		return { name: months[m].name, rows, total: rows.reduce((s, r) => s + r.amount, 0) };
	});

	const payers = $derived.by(() => {
		const byAsset = new Map<string, { id: string; name: string; amount: number; count: number }>();
		for (const e of entries) {
			if (e.type !== 'DIVIDEND' || !e.asset || isRent(e)) continue;
			const p = byAsset.get(e.asset.id) ?? { id: e.asset.id, name: e.asset.displayName, amount: 0, count: 0 };
			p.amount += e.amount.amount;
			p.count += 1;
			byAsset.set(e.asset.id, p);
		}
		const sorted = [...byAsset.values()].sort((a, b) => b.amount - a.amount).slice(0, 8);
		const max = sorted[0]?.amount || 1;
		return sorted.map((p) => ({ ...p, width: (p.amount / max) * 100 }));
	});

	const groups = $derived.by(() => {
		const fmt = new Intl.DateTimeFormat(undefined, { month: 'long' });
		const out: { label: string; total: number; rows: typeof entries }[] = [];
		for (const e of entries) {
			const label = fmt.format(e.time);
			let m = out[out.length - 1];
			if (!m || m.label !== label) out.push((m = { label, total: 0, rows: [] }));
			m.rows.push(e);
			m.total += e.amount.amount;
		}
		return out;
	});

	function title(e: (typeof entries)[number]) {
		if (e.type === 'SELL') return `Sold ${e.asset?.displayName ?? ''}`;
		return describeTransaction({ type: e.type, units: 0, asset: e.asset }).title;
	}
</script>

<div class="mb-6 flex flex-wrap items-center gap-3">
	<div class="flex-1">
		<h1 class="text-lg font-semibold">Income</h1>
		<p class="text-[13px] text-muted">What your money paid out: dividends, interest, rent and the result of completed sales.</p>
	</div>
	<Segmented label="Year" options={years.map((y) => ({ value: y, label: y }))} bind:value={year} onchange={loadYear} />
</div>

<div class="flex flex-col gap-6 transition-opacity {navigating.to?.route.id === '/income' ? 'opacity-60' : ''}">
	<StatStrip {stats} />

	<div class="grid items-start gap-5 lg:grid-cols-[3fr_2fr]">
		<Panel title="Payouts by month">
			<div class="flex h-72 items-end gap-1.5 pt-2" role="img" aria-label="Dividends and interest per month">
				{#each months as m, i (m.label)}
					<div
						class="relative flex h-full flex-1 flex-col items-center justify-end gap-1 outline-none"
						role="button"
						tabindex="0"
						aria-label={m.title}
						onmouseenter={() => (hovered = i)}
						onmouseleave={() => (hovered = null)}
						onfocus={() => (hovered = i)}
						onblur={() => (hovered = null)}
						onclick={() => (selected = selected === i ? null : i)}
						onkeydown={(e) => {
							if (e.key === 'Enter' || e.key === ' ') {
								e.preventDefault();
								selected = selected === i ? null : i;
							}
						}}
					>
						{#if hovered === i && m.total}
							<div
								class="num pointer-events-none absolute bottom-full z-10 mb-1 w-44 rounded-lg border border-line bg-raised p-2 text-xs shadow-md {i < 3 ? 'left-0' : i > 8 ? 'right-0' : 'left-1/2 -translate-x-1/2'}"
								role="tooltip"
							>
								<div class="mb-1 flex justify-between font-medium">
									<span>{m.name}</span>
									<span>{formatMoney(money(m.total))}</span>
								</div>
								{#each m.pieces as p (p.label)}
									<div class="flex items-center gap-1.5 text-muted">
										<span class="size-2 shrink-0 rounded-[2px] {p.color}"></span>
										<span class="flex-1">{p.label}</span>
										<span class="text-fg">{formatMoney(money(p.amount))}</span>
									</div>
								{/each}
								<p class="mt-1 text-[10px] text-muted">{selected === i ? 'Click to unpin' : 'Click for the list'}</p>
							</div>
						{/if}
						<div class="flex h-full w-full max-w-8 flex-col transition-opacity {(hovered ?? selected) !== null && hovered !== i && selected !== i ? 'opacity-60' : ''}">
							<div class="flex flex-1 flex-col justify-end">
								<div class="flex flex-col justify-end" style="height: {m.dividends + m.interest + m.rent + m.expected + m.gains}%">
									{#if m.expected}
										<span class="rounded-t-[3px] border border-dashed border-accent/60 bg-accent/15" style="flex: {m.expected} 1 0"></span>
									{/if}
									<span class="bg-pos/70 {m.expected ? '' : 'rounded-t-[3px]'}" style="flex: {m.gains} 1 0"></span>
									<span class="bg-accent/25 {m.expected || m.gains ? '' : 'rounded-t-[3px]'}" style="flex: {m.rent} 1 0"></span>
									<span class="bg-accent/45 {m.expected || m.gains || m.rent ? '' : 'rounded-t-[3px]'}" style="flex: {m.interest} 1 0"></span>
									<span class="bg-accent {m.interest || m.rent || m.gains || m.expected ? '' : 'rounded-t-[3px]'}" style="flex: {m.dividends} 1 0"></span>
								</div>
							</div>
							{#if lossSpace}
								<div class="border-t border-line" style="height: {lossSpace * 100}%">
									<span class="block rounded-b-[3px] bg-neg/70" style="height: {m.loss}%"></span>
								</div>
							{/if}
						</div>
						<span class="text-[10px] {selected === i ? 'font-semibold text-fg' : 'text-muted'}">{m.label}</span>
					</div>
				{/each}
			</div>
			<div class="flex gap-4 text-xs text-muted">
				<span class="flex items-center gap-1.5"><span class="size-2 rounded-[2px] bg-accent"></span>Dividends</span>
				<span class="flex items-center gap-1.5"><span class="size-2 rounded-[2px] bg-accent/45"></span>Interest</span>
				{#if g.rent.amount || expectedRent}
					<span class="flex items-center gap-1.5"><span class="size-2 rounded-[2px] bg-accent/25"></span>Rent</span>
				{/if}
				{#if months.some((m) => m.gains)}
					<span class="flex items-center gap-1.5"><span class="size-2 rounded-[2px] bg-pos/70"></span>Sales</span>
				{/if}
				{#if lossSpace}
					<span class="flex items-center gap-1.5"><span class="size-2 rounded-[2px] bg-neg/70"></span>Losses</span>
				{/if}
				{#if expected.length}
					<span class="flex items-center gap-1.5"><span class="size-2 rounded-[2px] border border-dashed border-accent/60 bg-accent/15"></span>Expected</span>
				{/if}
			</div>
		</Panel>

		<Panel title={monthRows ? `${monthRows.name}` : 'Top dividend payers'}>
			{#snippet aside()}
				{#if monthRows}
					<button type="button" class="text-xs text-muted hover:text-fg" onclick={() => (selected = null)}>Top payers</button>
				{/if}
			{/snippet}
			<div class="min-h-72">
			{#if monthRows}
				{#if monthRows.rows.length}
					<ul class="num flex flex-col text-[13px]">
						{#each monthRows.rows as r (r.key)}
							<li class="flex items-center justify-between gap-3 border-t border-line py-1.5 first:border-t-0 {r.expected ? 'text-muted' : ''}">
								<span class="truncate">{formatDate(r.time)} · {r.name}</span>
								<span class="shrink-0">{r.expected ? '≈ ' : ''}{formatMoney(money(r.amount))}</span>
							</li>
						{/each}
						<li class="flex justify-between gap-3 border-t border-line pt-1.5 font-semibold">
							<span>Total</span>
							<span>{formatMoney(money(monthRows.total))}</span>
						</li>
					</ul>
				{:else}
					<p class="text-sm text-muted">Nothing paid out in {monthRows.name}.</p>
				{/if}
			{:else if payers.length}
				<ul class="num flex flex-col gap-2 text-[13px]">
					{#each payers as p (p.id)}
						<li>
							<a href="/holdings/{p.id}" class="flex justify-between gap-3 hover:underline">
								<span class="truncate">{p.name}</span>
								<span class="shrink-0">{formatMoney(money(p.amount))}</span>
							</a>
							<div class="mt-1 flex items-center gap-2">
								<span class="h-1.5 flex-1 overflow-hidden rounded-full bg-line">
									<span class="block h-full rounded-full bg-accent" style="width: {p.width}%"></span>
								</span>
								<span class="w-16 text-right text-[11px] text-muted">{p.count} {p.count === 1 ? 'payment' : 'payments'}</span>
							</div>
						</li>
					{/each}
				</ul>
			{:else}
				<p class="text-sm text-muted">No dividends in {year}.</p>
			{/if}
			</div>
		</Panel>
	</div>

	{#if expected.length}
		<section class="flex flex-col gap-4" aria-label="Expected until year end">
			<div class="num flex items-baseline justify-between border-b border-dashed border-line px-1 pb-1.5">
				<h2 class="text-sm font-semibold">Still expected in {year}</h2>
				<span class="text-xs font-semibold text-muted">{formatSignedMoney(money(expectedTotal))}</span>
			</div>
			<ul class="flex flex-col gap-px">
				{#each expected as f (f.schedule.id + f.date.toISOString())}
					<li>
						<a
							href="/cash-accounts/{f.schedule.cashAccount.id}"
							class="num grid grid-cols-[2.75rem_1.75rem_1fr_auto] items-center gap-3 rounded-lg px-2.5 py-2 hover:bg-raised"
						>
							<span class="text-xs text-muted">
								{new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short' }).format(f.date)}
							</span>
							<span class="grid size-7 place-items-center rounded-md border border-dashed border-line text-muted">
								<Icon name={f.schedule.type === 'DIVIDEND' ? 'coin' : 'percent'} size={14} />
							</span>
							<span class="min-w-0">
								<span class="block truncate">{f.schedule.displayName}</span>
								<span class="block truncate text-xs text-muted">
									{f.schedule.asset?.displayName ?? f.schedule.cashAccount.displayName} · from the schedule, not booked yet
								</span>
							</span>
							<span class="font-medium text-muted">≈ {formatSignedMoney(f.amount)}</span>
						</a>
					</li>
				{/each}
			</ul>
		</section>
	{/if}

	<section class="flex flex-col gap-4">
		<h2 class="text-sm font-semibold">Events</h2>
		{#if groups.length === 0}
			<p class="rounded-xl border border-dashed border-line px-4 py-8 text-center text-sm text-muted">
				Nothing realized in {year}.
			</p>
		{/if}
		{#each groups as m (m.label)}
			<section aria-label={m.label}>
				<div class="num flex items-baseline justify-between border-b border-line px-1 pb-1.5">
					<h3 class="text-[13px] font-semibold">{m.label}</h3>
					<span class="text-xs font-semibold {toneOf(m.total)}">{formatSignedMoney(money(m.total))}</span>
				</div>
				<ul class="mt-1 flex flex-col gap-px">
					{#each m.rows as e (e.id)}
						<li>
							<a
								href="/transactions/{e.id}"
								class="num grid grid-cols-[2.75rem_1.75rem_1fr_auto] items-center gap-3 rounded-lg px-2.5 py-2 hover:bg-raised"
							>
								<span class="text-xs text-muted">
									{new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short' }).format(e.time)}
								</span>
								<span class="grid size-7 place-items-center rounded-md border border-line bg-raised text-muted">
									<Icon name={e.type === 'SELL' ? 'minus' : describeTransaction({ type: e.type, units: 0, asset: null }).icon} size={14} />
								</span>
								<span class="min-w-0">
									<span class="block truncate">{title(e)}</span>
									<span class="block truncate text-xs text-muted">
										{e.portfolio?.displayName ?? e.cashAccount?.displayName ?? ''}
									</span>
								</span>
								<span class="font-medium {toneOf(e.amount.amount)}">{formatSignedMoney(e.amount)}</span>
							</a>
						</li>
					{/each}
				</ul>
			</section>
		{/each}
	</section>
</div>
