<!-- Loaded showing a value, for its test. -->
<script lang="ts">
	import Loaded from '#lib/components/Loaded.svelte';

	let { value }: { value: Promise<string> } = $props();
</script>

<Loaded {value}>{#snippet children(text)}<p>{text}</p>{/snippet}</Loaded>
