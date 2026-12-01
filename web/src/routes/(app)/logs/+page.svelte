<script lang="ts">
	import type { PageProps } from './$types';
	import LogsPage from './LogsPage.svelte';

	let { data }: PageProps = $props();
</script>

<LogsPage {data} />
