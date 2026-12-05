<!--
@component
The deleted projects whose data is not purged yet, for admins, with Restore. A restore refused
because another project took the name asks for a new one. Nothing shows without any.
-->
<script lang="ts">
	import { deletedProjectKeepDays, help } from '#lib/api/catalog.gen.ts';
	import Badge from '#lib/components/Badge.svelte';
	import ConfirmButton from '#lib/components/ConfirmButton.svelte';
	import FormDialog from '#lib/components/FormDialog.svelte';
	import { sectionTitleClasses } from '#lib/components/heading.ts';
	import Hint from '#lib/components/Hint.svelte';
	import Table from '#lib/components/Table.svelte';
	import type { TableColumn } from '#lib/components/table.ts';
	import Time from '#lib/components/Time.svelte';
	import { FormState } from '#lib/form.svelte.ts';
	import { reloadAfter } from '#lib/reload.ts';
	import { session } from '#lib/session.svelte.ts';
	import ProjectNameField from './ProjectNameField.svelte';
	import {
		restoreConfirmation,
		restoredMessage,
		restoreProject,
		takenName,
		type DeletedProject,
		type Restore
	} from './deletedProjects.ts';

	type Props = { projects: DeletedProject[]; restore?: Restore };

	let { projects, restore = restoreProject }: Props = $props();

	type Column = TableColumn<'project' | 'deleted' | 'purged' | 'size' | 'actions'>;

	const columns: Column[] = [
		{ key: 'project', label: 'Project' },
		{ key: 'deleted', label: 'Deleted' },
		{ key: 'purged', label: 'Purged' },
		{ key: 'size', label: 'Size', number: true },
		{ key: 'actions', label: 'Actions', actions: true }
	];

	const hints = help.fields['Deleted projects'];

	let renaming: DeletedProject | undefined = $state();
	let renameOpen = $state(false);
	let newName = $state('');
	const renameForm = new FormState(() => newName.trim());

	async function restoreAs(project: DeletedProject, name?: string) {
		await restore(project, name);
		reloadAfter(restoredMessage(name ?? project.name));
	}

	// A taken name closes the question and opens the name dialog with its problem.
	async function confirmRestore(project: DeletedProject) {
		try {
			await restoreAs(project);
		} catch (failure) {
			const problem = takenName(failure);

			if (!problem) throw failure;

			renaming = project;
			newName = '';
			renameForm.reset();
			renameForm.fields = { name: problem };
			renameOpen = true;
		}
	}

	async function saveRename() {
		if (renaming) await restoreAs(renaming, newName.trim());
	}
</script>

{#if session.current.can_administer && projects.length}
	<section class="mt-5">
		<h2 class={[sectionTitleClasses, 'mb-2.5']}>
			Deleted projects <Hint text={hints.Purged} />
		</h2>
		<p class="mb-2.5 text-xs text-muted">
			Kept {deletedProjectKeepDays} days after the delete, then their data is deleted.
		</p>
		<Table
			{columns}
			rows={projects}
			rowKey={(project: DeletedProject) => project.id}
			label="Deleted projects"
		>
			{#snippet cell(project: DeletedProject, column: Column)}
				{#if column.key === 'project'}
					<Badge tone="project" label={project.label} />
					<div class="text-xs text-muted">#{project.id}</div>
				{:else if column.key === 'deleted'}
					<Time at={project.deleted_at} />
				{:else if column.key === 'purged'}
					<Time at={project.purge_at} />
				{:else if column.key === 'size'}
					{project.size}
				{:else}
					<ConfirmButton
						variant="default"
						icon="restore"
						title={hints.Restore}
						confirm={restoreConfirmation(project)}
						action={() => confirmRestore(project)}
					>
						Restore
					</ConfirmButton>
				{/if}
			{/snippet}
		</Table>
	</section>
{/if}

<FormDialog
	title="Restore {renaming?.name ?? ''} under a new name"
	bind:open={renameOpen}
	form={renameForm}
	save={saveRename}
	submitLabel="Restore"
>
	<ProjectNameField bind:value={newName} error={renameForm.fields.name} />
</FormDialog>
