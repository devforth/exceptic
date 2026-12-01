<!--
@component
What a page shows while its data loads: Skeleton blocks for a heading and its content.
-->
<script lang="ts">
	import Skeleton from './Skeleton.svelte';
</script>

<div class="flex flex-col gap-5" role="status" aria-label="Loading">
	<Skeleton class="h-7 w-56" />
	<Skeleton lines={4} />
</div>
