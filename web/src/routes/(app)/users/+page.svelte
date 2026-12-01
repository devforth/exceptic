<script lang="ts">
	import Loaded from '#lib/components/Loaded.svelte';
	import type { PageProps } from './$types';
	import UsersPage from './UsersPage.svelte';

	let { data }: PageProps = $props();
</script>

<Loaded value={data.loaded}>
	{#snippet children(loaded)}<UsersPage data={loaded} />{/snippet}
</Loaded>
