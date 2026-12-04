<!--
@component
"Retry now (N)": the messages of the connections that wait for a retry are sent again at once,
for when the cause was fixed outside this server.
-->
<script lang="ts">
	import { errorMessage } from '#lib/api/client.ts';
	import Button from '#lib/components/Button.svelte';
	import { retriedMessage, retryNow } from '#lib/notifications.ts';
	import { reloadAfter } from '#lib/reload.ts';
	import { toast } from '#lib/toast.svelte.ts';

	let { connectionIds, waiting }: { connectionIds: string[]; waiting: number } = $props();

	let busy = $state(false);

	async function retry() {
		busy = true;

		try {
			await retryNow(connectionIds);
			reloadAfter(retriedMessage);
		} catch (failure) {
			toast.show(errorMessage(failure), 'error');
		} finally {
			busy = false;
		}
	}
</script>

<Button
	icon="retry"
	{busy}
	title="{waiting} message(s) wait for a retry: send them again now"
	onclick={retry}
>
	Retry now ({waiting})
</Button>
