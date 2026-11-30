<!--
@component
What a page shows while its data loads: the LoadingBar of a busy Table.
-->
<script lang="ts">
	import LoadingBar from './LoadingBar.svelte';
</script>

<div role="status" aria-label="Loading">
	<LoadingBar />
</div>
