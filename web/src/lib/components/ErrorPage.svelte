<!--
@component
The page of an error: StatusPage for a 404 or a 403 (with the server's reason), the
message otherwise; the router's error by default, or a refused load's (Loaded).
-->
<script lang="ts">
	import { page } from '$app/state';
	import { somethingWrong } from '#lib/api/client.ts';
	import Notice from './Notice.svelte';
	import PageTitle from './PageTitle.svelte';
	import StatusPage from './StatusPage.svelte';

	let { status, message }: { status?: number; message?: string } = $props();

	const shown = $derived(
		status === undefined
			? { status: page.status, message: page.error?.message }
			: { status, message }
	);
</script>

{#if shown.status === 404 || shown.status === 403}
	<StatusPage status={shown.status} detail={shown.message} />
{:else}
	<PageTitle title="Error" />
	<Notice tone="error">{shown.message ?? somethingWrong}</Notice>
{/if}
