<script lang="ts">
	import Deferred from '#lib/components/ui/Deferred.svelte';
	import CashAccount from './CashAccount.svelte';
	import type { PageProps } from './$types';

	let { data }: PageProps = $props();
</script>

<Deferred value={data.account} key={`${data.shell?.me.activePerson?.id ?? ''}/${data.id}`}>
	{#snippet children(account)}
		<CashAccount data={account} />
	{/snippet}
</Deferred>
