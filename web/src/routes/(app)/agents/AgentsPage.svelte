<script lang="ts">
	import Card from '#lib/components/Card.svelte';
	import PageHeading from '#lib/components/PageHeading.svelte';
	import ConnectedApps from './ConnectedApps.svelte';
	import McpSetup from './McpSetup.svelte';
	import { session } from '#lib/session.svelte.ts';
	import type { LoadedData } from '#lib/deferred.ts';
	import type { PageData } from './$types';

	let { data }: { data: LoadedData<PageData> } = $props();
</script>

<PageHeading title="MCP" />

<!-- As in the design: the setup and the connected apps in one card, 920px wide. -->
<div class="max-w-230">
	<Card>
		<McpSetup setup={data.setup} appName={session.current.app_name} />
		<ConnectedApps agents={data.agents} />
	</Card>
</div>
