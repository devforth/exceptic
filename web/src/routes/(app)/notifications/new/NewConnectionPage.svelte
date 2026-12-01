<script lang="ts">
	import { resolve } from '$app/paths';
	import Breadcrumbs from '#lib/components/Breadcrumbs.svelte';
	import PageHeading from '#lib/components/PageHeading.svelte';
	import ConnectionForm from '../ConnectionForm.svelte';
	import { session } from '#lib/session.svelte.ts';
	import type { PageData } from './$types';

	let { data }: { data: Awaited<PageData['loaded']> } = $props();
</script>

<Breadcrumbs
	items={[
		{ label: 'Notifications', href: resolve('/(app)/notifications') },
		{ label: 'Add connection', href: resolve('/(app)/notifications/new') }
	]}
/>
<PageHeading title="Add connection" />

<ConnectionForm
	defaults={data.defaults}
	projects={data.projects}
	viewerAll={session.current.all_projects}
/>
