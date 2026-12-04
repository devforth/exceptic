<script lang="ts">
	import Breadcrumbs from '#lib/components/Breadcrumbs.svelte';
	import { section } from '#lib/nav.ts';
	import PageHeading from '#lib/components/PageHeading.svelte';
	import ConnectionForm from '../ConnectionForm.svelte';
	import type { LoadedData } from '#lib/deferred.ts';
	import type { PageData } from './$types';

	let { data }: { data: LoadedData<PageData> } = $props();
</script>

<Breadcrumbs parents={[section('notifications')]} current="Add connection" />
<PageHeading title="Add connection" />

<ConnectionForm defaults={data.defaults} projects={data.projects} />
