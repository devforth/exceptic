<script lang="ts">
	import Loaded from '#lib/components/Loaded.svelte';
	import type { PageProps } from './$types';
	import ProjectSettingsPage from './ProjectSettingsPage.svelte';

	let { data }: PageProps = $props();
</script>

<Loaded value={data.loaded}>
	{#snippet children(loaded)}<ProjectSettingsPage data={loaded} />{/snippet}
</Loaded>
