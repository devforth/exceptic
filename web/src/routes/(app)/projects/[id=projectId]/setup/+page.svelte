<script lang="ts">
	import Loaded from '#lib/components/Loaded.svelte';
	import type { PageProps } from './$types';
	import ProjectSetupPage from './ProjectSetupPage.svelte';

	let { data }: PageProps = $props();
</script>

<Loaded value={data.loaded}>
	{#snippet children(loaded)}<ProjectSetupPage data={loaded} />{/snippet}
</Loaded>
