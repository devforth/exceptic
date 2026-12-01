<script lang="ts">
	import Loaded from '#lib/components/Loaded.svelte';
	import type { PageProps } from './$types';
	import DeliveryLogPage from './DeliveryLogPage.svelte';

	let { data }: PageProps = $props();
</script>

<Loaded value={data.loaded}>
	{#snippet children(loaded)}<DeliveryLogPage data={loaded} />{/snippet}
</Loaded>
