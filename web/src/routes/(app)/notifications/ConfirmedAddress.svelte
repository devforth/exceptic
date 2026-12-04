<!-- An email address of a connection, with when it was confirmed once it is. -->
<script lang="ts">
	import Time from '#lib/components/Time.svelte';

	type Props = { address: string; confirmed: boolean; verifiedAt?: string | null };

	let { address, confirmed, verifiedAt }: Props = $props();
</script>

<p class="flex flex-wrap items-center gap-2">
	<b>{address}</b>
	{#if confirmed}
		<span class="text-sm text-success">
			✓ confirmed{#if verifiedAt}&nbsp;<Time at={verifiedAt} />{/if}
		</span>
	{/if}
</p>
