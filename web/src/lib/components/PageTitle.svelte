<!--
@component
The title of the browser tab: the page, then the app name.
-->
<script lang="ts">
	import { session } from '#lib/session.svelte.ts';

	let { title }: { title: string } = $props();

	const appName = $derived(session.value?.app_name);
</script>

<svelte:head>
	<title>{appName ? `${title} · ${appName}` : title}</title>
</svelte:head>
