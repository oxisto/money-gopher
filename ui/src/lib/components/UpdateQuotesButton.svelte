<script lang="ts">
	import { graphql, mutate } from '#lib/graphql/client.js';
	import Button from './ui/Button.svelte';
	import ErrorNote from './ui/ErrorNote.svelte';

	let { onupdated }: { onupdated: () => void } = $props();

	const triggerQuoteUpdate = graphql(`
		mutation TriggerQuoteUpdate {
			triggerQuoteUpdate {
				updatedListings
				errors
			}
		}
	`);

	const backfillQuotes = graphql(`
		mutation BackfillQuotes($from: Time!) {
			backfillQuotes(from: $from) {
				updatedListings
				errors
			}
		}
	`);

	/** How far back "Load history" reaches: five full calendar years. */
	const historyYears = 5;

	let busy = $state<'update' | 'history' | null>(null);
	let message = $state<string | null>(null);
	let error = $state<string | null>(null);

	function report(data: { updatedListings: number; errors: string[] } | undefined, verb: string) {
		if (!data) return;
		message = `${verb} ${data.updatedListings} listing${data.updatedListings === 1 ? '' : 's'}.`;
		error = data.errors.length ? data.errors.join('; ') : null;
		if (data.updatedListings > 0) {
			onupdated();
		}
	}

	async function update() {
		busy = 'update';
		message = null;
		error = null;

		const result = await mutate(triggerQuoteUpdate, {});
		busy = null;

		if (result.error) {
			error = result.error;
			return;
		}
		report(result.data?.triggerQuoteUpdate, 'Updated');
	}

	async function loadHistory() {
		busy = 'history';
		message = null;
		error = null;

		const from = new Date(Date.UTC(new Date().getUTCFullYear() - historyYears, 0, 1));
		const result = await mutate(backfillQuotes, { from });
		busy = null;

		if (result.error) {
			error = result.error;
			return;
		}
		report(result.data?.backfillQuotes, 'Filled the history of');
	}
</script>

<div class="flex items-center gap-3">
	{#if message}
		<span class="text-[13px] text-muted">{message}</span>
	{/if}
	<Button variant="secondary" disabled={busy !== null} onclick={loadHistory}>
		{busy === 'history' ? 'Loading…' : 'Load history'}
	</Button>
	<Button variant="secondary" disabled={busy !== null} onclick={update}>
		{busy === 'update' ? 'Updating…' : 'Update quotes'}
	</Button>
</div>
<ErrorNote message={error} />
