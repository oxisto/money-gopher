<script lang="ts" generics="T">
	import type { Snippet } from 'svelte';
	import ErrorNote from './ErrorNote.svelte';

	// A page renders at once and fills in when its data arrives: the load
	// function hands over its query unawaited, so a click navigates
	// straight away instead of waiting for the server.
	//
	// The last data stays on screen while a reload of the same page runs
	// (after a change, refreshAll() reloads everything): blanking the page
	// on every save would be worse than the wait it saves. A different key
	// (another account, another person) shows the placeholder instead, so
	// one account's rows never stand in for another's.
	let {
		value,
		key = '',
		children
	}: {
		value: Promise<T>;
		key?: string;
		children: Snippet<[T]>;
	} = $props();

	let resolved = $state<{ key: string; value: T } | null>(null);
	let error = $state<string | null>(null);

	$effect(() => {
		const promise = value;
		const k = key;
		let current = true;
		error = null;
		promise.then(
			(v) => {
				if (current) resolved = { key: k, value: v };
			},
			(e: unknown) => {
				if (current) error = e instanceof Error ? e.message : String(e);
			}
		);
		return () => {
			current = false;
		};
	});

	const shown = $derived(resolved && resolved.key === key ? resolved.value : null);
</script>

{#if error}
	<ErrorNote message={error} />
{:else if shown !== null}
	{@render children(shown)}
{:else}
	<!-- Only after a moment: a page that loads quickly never flashes it. -->
	<div class="placeholder flex flex-col gap-4" aria-busy="true" aria-label="Loading">
		<div class="h-8 w-56 rounded-md bg-hover"></div>
		<div class="grid grid-cols-2 gap-3 md:grid-cols-4">
			<div class="h-16 rounded-xl bg-hover"></div>
			<div class="h-16 rounded-xl bg-hover"></div>
			<div class="h-16 rounded-xl bg-hover"></div>
			<div class="h-16 rounded-xl bg-hover"></div>
		</div>
		<div class="h-64 rounded-xl bg-hover"></div>
	</div>
{/if}

<style>
	.placeholder {
		opacity: 0;
		animation:
			appear 0.2s ease-out 0.15s forwards,
			pulse 1.6s ease-in-out 0.35s infinite;
	}
	@keyframes appear {
		to {
			opacity: 1;
		}
	}
	@keyframes pulse {
		50% {
			opacity: 0.6;
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.placeholder {
			animation: appear 0s linear 0.15s forwards;
		}
	}
</style>
