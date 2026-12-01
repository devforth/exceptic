<script lang="ts">
	import Loaded from '#lib/components/Loaded.svelte';
	import type { PageProps } from './$types';
	import NewConnectionPage from './NewConnectionPage.svelte';

	let { data }: PageProps = $props();
</script>

<Loaded value={data.loaded}>
	{#snippet children(loaded)}<NewConnectionPage data={loaded} />{/snippet}
</Loaded>
