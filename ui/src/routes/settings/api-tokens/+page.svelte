<script lang="ts">
	import { refreshAll } from '$app/navigation';
	import Button from '#lib/components/ui/Button.svelte';
	import ErrorNote from '#lib/components/ui/ErrorNote.svelte';
	import Panel from '#lib/components/ui/Panel.svelte';
	import { formatDate } from '#lib/format.js';
	import { graphql, mutate } from '#lib/graphql/client.js';
	import type { PageProps } from './$types';

	let { data }: PageProps = $props();

	const Create = graphql(`
		mutation CreateAPIToken($name: String!, $scope: APITokenScope!, $days: Int!) {
			createAPIToken(name: $name, scope: $scope, expiresInDays: $days) { token }
		}
	`);
	const Revoke = graphql(`
		mutation RevokeAPIToken($id: ID!) {
			revokeAPIToken(id: $id)
		}
	`);

	let name = $state('');
	let scope = $state<'READ' | 'WRITE'>('READ');
	let days = $state(90);
	let busy = $state(false);
	let error = $state<string | null>(null);
	// The token as made, shown until the page is left: it is never shown again.
	let created = $state<string | null>(null);
	let copied = $state(false);

	async function create(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		const result = await mutate(Create, { name: name.trim(), scope, days });
		busy = false;
		error = result.error;
		if (result.data) {
			created = result.data.createAPIToken.token;
			copied = false;
			name = '';
			await refreshAll();
		}
	}

	async function revoke(id: string, label: string) {
		if (!confirm(`Revoke “${label}”? Scripts using it stop working at once.`)) return;
		const result = await mutate(Revoke, { id });
		error = result.error;
		if (!result.error) await refreshAll();
	}

	async function copy() {
		if (!created) return;
		await navigator.clipboard.writeText(created);
		copied = true;
	}

	const expired = (t: { expiresAt: Date }) => new Date(t.expiresAt) < new Date();
</script>

<div class="mb-6">
	<h1 class="text-lg font-semibold">API tokens</h1>
	<p class="text-[13px] text-muted">
		A token lets a script or tool use Money Gopher's API as your login, without signing in. It sends the token as
		<code class="num">Authorization: Bearer …</code> to <code class="num">/graphql</code> and sees the first person your
		login has access to, or the one an <code class="num">X-Person-ID</code> header names.
	</p>
</div>

<div class="flex max-w-2xl flex-col gap-6">
	<Panel title="New token">
		{#if created}
			<div class="flex flex-col gap-2 rounded-md border border-line bg-raised p-3">
				<p class="text-sm font-medium">Copy the token now: it is not shown again.</p>
				<div class="flex gap-2">
					<input readonly value={created} aria-label="New token" class="num h-9 flex-1 px-3 text-xs" onfocus={(e) => e.currentTarget.select()} />
					<Button onclick={copy}>{copied ? 'Copied' : 'Copy'}</Button>
				</div>
				<p class="text-xs text-muted">Keep it where you keep passwords; anyone with it can act as you.</p>
			</div>
		{/if}
		<form class="flex flex-col gap-3" onsubmit={create}>
			<label class="flex flex-col gap-1 text-[13px]">
				<span class="text-muted">Name</span>
				<input bind:value={name} placeholder="What uses it, e.g. Claude Code" class="h-9 px-3" required />
			</label>
			<div class="flex flex-wrap gap-4">
				<label class="flex flex-col gap-1 text-[13px]">
					<span class="text-muted">Access</span>
					<select bind:value={scope} class="h-9 min-w-32 px-2">
						<option value="READ">Read only</option>
						<option value="WRITE">Read and write</option>
					</select>
				</label>
				<label class="flex flex-col gap-1 text-[13px]">
					<span class="text-muted">Expires after</span>
					<select bind:value={days} class="h-9 min-w-32 px-2">
						<option value={7}>7 days</option>
						<option value={30}>30 days</option>
						<option value={90}>90 days</option>
						<option value={365}>1 year</option>
					</select>
				</label>
			</div>
			<p class="text-xs text-muted">
				{scope === 'READ'
					? 'Read only: queries and document downloads. The API it reaches has no mutations at all.'
					: 'Read and write: everything you can do yourself, except making more tokens.'}
			</p>
			<div><Button type="submit" disabled={busy || !name.trim()}>{busy ? 'Creating…' : 'Create token'}</Button></div>
		</form>
		<ErrorNote message={error} />
	</Panel>

	<Panel title="Your tokens">
		{#if data.apiTokens.length === 0}
			<p class="text-sm text-muted">No tokens yet.</p>
		{:else}
			<ul class="flex flex-col divide-y divide-line">
				{#each data.apiTokens as t (t.id)}
					<li class="flex flex-wrap items-center gap-3 py-2.5">
						<div class="min-w-40 flex-1">
							<p class="text-sm font-medium">
								{t.name}
								<span class="ml-1.5 rounded-full border border-line px-1.5 py-px text-[11px] font-normal text-muted"
									>{t.scope === 'READ' ? 'Read only' : 'Read and write'}</span
								>
							</p>
							<p class="text-xs text-muted">
								Created {formatDate(new Date(t.createdAt))} ·
								{#if expired(t)}<span class="text-neg">expired {formatDate(new Date(t.expiresAt))}</span>{:else}expires
									{formatDate(new Date(t.expiresAt))}{/if} ·
								{t.lastUsedAt ? `last used ${formatDate(new Date(t.lastUsedAt))}` : 'never used'}
							</p>
						</div>
						<Button variant="secondary" onclick={() => revoke(t.id, t.name)}>Revoke</Button>
					</li>
				{/each}
			</ul>
		{/if}
	</Panel>
</div>
