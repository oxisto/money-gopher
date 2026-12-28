<script lang="ts">
	import { onMount } from 'svelte';
	import { loadOtherAccounts, others } from '#lib/other-accounts.svelte.js';

	// Options for a select of accounts: those of the other people this
	// login may see, one group per person, after the person's own.
	let { exclude = [], currency }: { exclude?: string[]; currency?: string } = $props();

	onMount(() => {
		loadOtherAccounts();
	});
</script>

{#each others.persons as p (p.id)}
	{@const list = p.accounts.filter((a) => !exclude.includes(a.id) && (!currency || a.currency === currency))}
	{#if list.length > 0}
		<optgroup label={p.displayName}>
			{#each list as a (a.id)}
				<option value={a.id}>{a.displayName}</option>
			{/each}
		</optgroup>
	{/if}
{/each}
