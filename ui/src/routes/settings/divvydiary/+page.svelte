<script lang="ts">
	import { refreshAll } from '$app/navigation';
	import Button from '#lib/components/ui/Button.svelte';
	import ErrorNote from '#lib/components/ui/ErrorNote.svelte';
	import Panel from '#lib/components/ui/Panel.svelte';
	import { graphql, mutate } from '#lib/graphql/client.js';
	import type { PageProps } from './$types';

	let { data }: PageProps = $props();

	const SetKey = graphql(`
		mutation SetDivvyDiaryKey($key: String) {
			setDivvyDiaryKey(key: $key) { configured }
		}
	`);
	const Link = graphql(`
		mutation LinkDivvyDiaryPortfolio($portfolioID: ID!, $target: ID) {
			linkDivvyDiaryPortfolio(portfolioID: $portfolioID, divvyDiaryPortfolioID: $target) { id divvyDiaryPortfolioID }
		}
	`);
	const Sync = graphql(`
		mutation SyncDivvyDiary($portfolioID: ID!) {
			syncDivvyDiary(portfolioID: $portfolioID) { securities activities }
		}
	`);

	let key = $state('');
	let saving = $state(false);
	let keyError = $state<string | null>(null);

	async function saveKey(e: SubmitEvent) {
		e.preventDefault();
		saving = true;
		const result = await mutate(SetKey, { key });
		saving = false;
		keyError = result.error;
		if (!result.error) {
			key = '';
			await refreshAll();
		}
	}

	async function removeKey() {
		const result = await mutate(SetKey, { key: null });
		keyError = result.error;
		if (!result.error) await refreshAll();
	}

	// Per depot: what the last sync did, or why it failed.
	let status = $state<Record<string, { busy?: boolean; text?: string; error?: string | null }>>({});

	async function link(portfolioID: string, target: string) {
		const result = await mutate(Link, { portfolioID, target: target || null });
		status[portfolioID] = { error: result.error };
		if (!result.error) await refreshAll();
	}

	async function sync(portfolioID: string) {
		status[portfolioID] = { busy: true };
		const result = await mutate(Sync, { portfolioID });
		const s = result.data?.syncDivvyDiary;
		status[portfolioID] = {
			error: result.error,
			text: s ? `Sent ${s.securities} securities and ${s.activities} trades.` : undefined
		};
	}
</script>

<div class="mb-6">
	<h1 class="text-lg font-semibold">DivvyDiary</h1>
	<p class="text-[13px] text-muted">
		Keep your depots in DivvyDiary up to date: each one sends its positions, purchase prices and trades to a
		DivvyDiary portfolio. The key belongs to your login and serves every person you can see; the depots below
		are those of the person you have selected.
	</p>
</div>

<div class="flex max-w-2xl flex-col gap-6">
	<Panel title="API key">
		{#if data.divvyDiary.configured}
			<div class="flex flex-wrap items-center gap-3 text-sm">
				<span class="text-pos">Connected.</span>
				<span class="flex-1 text-muted">For every person of your login. The key is stored on the server and never shown again.</span>
				<Button variant="secondary" onclick={removeKey}>Remove key</Button>
			</div>
		{:else}
			<form class="flex flex-col gap-2" onsubmit={saveKey}>
				<p class="text-[13px] text-muted">
					Create a key in DivvyDiary under Settings → API, then paste it here. Money Gopher checks it with
					DivvyDiary before storing it.
				</p>
				<div class="flex gap-2">
					<input
						type="password"
						autocomplete="off"
						bind:value={key}
						placeholder="DivvyDiary API key"
						aria-label="DivvyDiary API key"
						class="h-9 flex-1 px-3"
						required
					/>
					<Button type="submit" disabled={saving || !key.trim()}>{saving ? 'Checking…' : 'Connect'}</Button>
				</div>
			</form>
		{/if}
		<ErrorNote message={keyError ?? data.divvyDiary.error ?? null} />
	</Panel>

	{#if data.divvyDiary.configured}
		<Panel title="Depots">
			<p class="text-[13px] text-muted">
				Several depots can share one DivvyDiary portfolio: they are always sent together, whichever one you sync.
			</p>
			{#if data.portfolios.length === 0}
				<p class="text-sm text-muted">This person has no depots yet.</p>
			{:else}
				<ul class="flex flex-col divide-y divide-line">
					{#each data.portfolios as p (p.id)}
						{@const s = status[p.id]}
						<li class="flex flex-col gap-1.5 py-2.5">
							<div class="flex flex-wrap items-center gap-2">
								<span class="min-w-32 flex-1 text-sm font-medium">{p.displayName}</span>
								<select
									aria-label="DivvyDiary portfolio for {p.displayName}"
									class="h-8 px-2 text-sm"
									value={p.divvyDiaryPortfolioID ?? ''}
									onchange={(e) => link(p.id, e.currentTarget.value)}
								>
									<option value="">Not uploaded</option>
									{#each data.divvyDiary.portfolios as d (d.id)}
										<option value={d.id}>{d.name}</option>
									{/each}
								</select>
								<Button
									variant="secondary"
									disabled={!p.divvyDiaryPortfolioID || s?.busy}
									onclick={() => sync(p.id)}>{s?.busy ? 'Sending…' : 'Sync now'}</Button
								>
							</div>
							{#if s?.text}<p class="text-xs text-pos">{s.text}</p>{/if}
							<ErrorNote message={s?.error ?? null} />
						</li>
					{/each}
				</ul>
			{/if}
		</Panel>
	{/if}
</div>
