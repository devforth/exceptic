<script lang="ts">
	import Loaded from '#lib/components/Loaded.svelte';
	import type { PageProps } from './$types';
	import IssuesPage from './IssuesPage.svelte';

	let { data }: PageProps = $props();
</script>

<Loaded value={data.loaded}>
	{#snippet children(loaded)}<IssuesPage data={loaded} />{/snippet}
</Loaded>
