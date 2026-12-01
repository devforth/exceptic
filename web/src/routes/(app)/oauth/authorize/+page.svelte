<script lang="ts">
	import Loaded from '#lib/components/Loaded.svelte';
	import type { PageProps } from './$types';
	import AuthorizePage from './AuthorizePage.svelte';

	let { data }: PageProps = $props();
</script>

<Loaded value={data.loaded}>
	{#snippet children(loaded)}<AuthorizePage data={loaded} />{/snippet}
</Loaded>
