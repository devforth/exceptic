<!--
A new user, with a temporary password shown once on their page.
-->
<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { post } from '#lib/api/client.ts';
	import Breadcrumbs from '#lib/components/Breadcrumbs.svelte';
	import PageHeading from '#lib/components/PageHeading.svelte';
	import { handOver } from '#lib/handoff.ts';
	import UserForm from '../UserForm.svelte';
	import type { UserInput } from '../users.ts';
	import { session } from '#lib/session.svelte.ts';
	import type { PageData } from './$types';

	let { data }: { data: Awaited<PageData['loaded']> } = $props();

	async function create({ access, ...input }: UserInput) {
		const { user, temporary_password } = await post('create_user', { ...input, ...access });

		handOver(user.id, temporary_password);
		// Back from the user's page skips the form, so it is not sent again.
		await goto(resolve('/(app)/users/[id]', { id: user.id }), { replaceState: true });
	}
</script>

<Breadcrumbs
	items={[
		{ label: 'Users', href: resolve('/(app)/users') },
		{ label: 'Add user', href: resolve('/(app)/users/new') }
	]}
/>
<PageHeading title="Add user" />

<UserForm
	projects={data.projects}
	viewerAll={session.current.all_projects}
	roles={session.current.assignable_roles ?? []}
	submitLabel="Add user"
	save={create}
/>
