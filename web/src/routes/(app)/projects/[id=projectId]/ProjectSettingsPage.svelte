<script lang="ts">
	import { goto } from '$app/navigation';
	import { reloadAfter } from '#lib/reload.ts';
	import { resolve } from '$app/paths';
	import { post } from '#lib/api/client.ts';
	import Breadcrumbs from '#lib/components/Breadcrumbs.svelte';
	import { section } from '#lib/nav.ts';
	import ConfirmButton from '#lib/components/ConfirmButton.svelte';
	import {
		deleteConfirmation,
		deleteProject,
		projectFormValues,
		projectInput,
		type ProjectFormValues
	} from '#lib/projects.ts';
	import ProjectForm from '../ProjectForm.svelte';
	import { session } from '#lib/session.svelte.ts';
	import type { LoadedData } from '#lib/deferred.ts';
	import type { PageData } from './$types';

	let { data }: { data: LoadedData<PageData> } = $props();

	const project = $derived(data.project);
	const id = $derived(project.id);

	const initial = $derived(projectFormValues(project));

	// The badges take a new name or color from the session, which the reload brings.
	async function save(values: ProjectFormValues, name: string) {
		await post('update_project', { project: String(id), name, ...projectInput(values) });
		reloadAfter('Saved.');
	}

	async function remove() {
		await deleteProject(project.id);
		await goto(resolve('/(app)/projects'));
	}
</script>

<Breadcrumbs parents={[section('projects')]} current={project.name} />
{#key project.id}
	<ProjectForm
		{id}
		name={project.name}
		{initial}
		budget={data.storage}
		usage={data.storage.projects?.[0]}
		{save}
		shareEditable={session.current.can_administer}
	>
		{#snippet actions()}
			{#if session.current.can_administer}
				<ConfirmButton icon="delete" confirm={deleteConfirmation(project.name)} action={remove}>
					Delete project
				</ConfirmButton>
			{/if}
		{/snippet}
	</ProjectForm>
{/key}
