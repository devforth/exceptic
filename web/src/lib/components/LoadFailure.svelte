<!--
@component
Why a list's rows could not load: an alert Notice above the list, with the message of the failure
(else `message`); nothing without a failure.
-->
<script lang="ts">
	import { errorMessage } from '#lib/api/client.ts';
	import Notice from './Notice.svelte';

	type Props = { failure: unknown; message: string };

	let { failure, message }: Props = $props();
</script>

{#if failure}
	<div class="mb-3">
		<Notice tone="error" alert>{errorMessage(failure, message)}</Notice>
	</div>
{/if}
