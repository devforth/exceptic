<!--
@component
A time as "5m ago", the exact UTC time in its tooltip; without one, missing in muted text.
-->
<script lang="ts">
	import { exactTime, timeAgo } from '#lib/format.ts';

	let { at, missing = '—' }: { at?: string | null; missing?: string } = $props();
</script>

{#if at}
	<time datetime={at} title={exactTime(at)} class="whitespace-nowrap">{timeAgo(at)}</time>
{:else}
	<span class="text-muted">{missing}</span>
{/if}
