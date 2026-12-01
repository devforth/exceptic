<!--
@component
A grey block standing in for text or a bar that is still loading (a card's content, a page);
tables show their loading with the LoadingBar instead. `class` sets its size; `lines` stacks that
many text lines, the last shorter.
-->
<script lang="ts">
	type Props = { lines?: number; class?: string };

	let { lines = 0, class: size = 'h-4 w-full' }: Props = $props();

	const block = 'animate-pulse rounded-control bg-hover motion-reduce:animate-none';
</script>

{#if lines}
	<div class="flex flex-col gap-2" aria-hidden="true">
		{#each { length: lines }, index (index)}
			<div class={[block, 'h-3.5', index === lines - 1 ? 'w-2/3' : 'w-full']}></div>
		{/each}
	</div>
{:else}
	<div class={[block, size]} aria-hidden="true"></div>
{/if}
