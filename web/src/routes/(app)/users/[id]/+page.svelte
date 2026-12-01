<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import Loaded from '#lib/components/Loaded.svelte';
	import { session } from '#lib/session.svelte.ts';
	import type { PageProps } from './$types';
	import UserPage from './UserPage.svelte';

	let { data, params }: PageProps = $props();

	// One's own name and password are changed on the account page: there at once, before the data.
	const own = $derived(params.id === session.current.user.id);

	$effect(() => {
		if (own) void goto(resolve('/(app)/account'), { replaceState: true });
	});
</script>

{#if !own}
	<Loaded value={data.loaded}>
		{#snippet children(loaded)}<UserPage data={loaded} />{/snippet}
	</Loaded>
{/if}
