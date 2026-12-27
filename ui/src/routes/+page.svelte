<script lang="ts">
	import Deferred from '#lib/components/ui/Deferred.svelte';
	import Overview from './Overview.svelte';
	import type { PageProps } from './$types';

	let { data }: PageProps = $props();
</script>

<Deferred value={data.overview} key={data.shell?.me.activePerson?.id ?? ''}>
	{#snippet children(overview)}
		<Overview data={overview} />
	{/snippet}
</Deferred>
