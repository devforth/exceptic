<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { help } from '#lib/api/catalog.gen.ts';
	import { errorMessage, post, type Item } from '#lib/api/client.ts';
	import Badge from '#lib/components/Badge.svelte';
	import Button from '#lib/components/Button.svelte';
	import Card from '#lib/components/Card.svelte';
	import Skeleton from '#lib/components/Skeleton.svelte';
	import Notice from '#lib/components/Notice.svelte';
	import Dialog from '#lib/components/Dialog.svelte';
	import FormDialog from '#lib/components/FormDialog.svelte';
	import Hint from '#lib/components/Hint.svelte';
	import LevelSummary from '#lib/components/LevelSummary.svelte';
	import type { MenuItem } from '#lib/components/menu.ts';
	import PageHeading from '#lib/components/PageHeading.svelte';
	import RowMenu from '#lib/components/RowMenu.svelte';
	import StatusText from '#lib/components/StatusText.svelte';
	import Table from '#lib/components/Table.svelte';
	import type { TableColumn } from '#lib/components/table.ts';
	import Time from '#lib/components/Time.svelte';
	import UsageBar from '#lib/components/UsageBar.svelte';
	import { withQuery } from '#lib/nav.ts';
	import {
		deleteConfirmation,
		deleteProject,
		droppedAcross,
		droppedLine,
		droppedSince,
		droppedSummary,
		droppedTotals,
		errorsKept,
		pauseConfirmation,
		bySize,
		partsBySize,
		usageSegments
	} from '#lib/projects.ts';
	import { FormState } from '#lib/form.svelte.ts';
	import { sharePercent } from '#lib/format.ts';
	import { toast } from '#lib/toast.svelte.ts';
	import ColorField from '#lib/components/ColorField.svelte';
	import ProjectNameField from './ProjectNameField.svelte';
	import { session } from '#lib/session.svelte.ts';
	import { Pending } from '#lib/pending.svelte.ts';
	import type { PageData } from './$types';

	let { data }: { data: Awaited<PageData['loaded']> } = $props();

	type Project = Item<'list_projects'>;
	type ProjectColumn = TableColumn<
		'project' | 'unresolved' | 'logs' | 'size' | 'received' | 'status' | 'actions'
	>;

	const columns: ProjectColumn[] = [
		{ key: 'project', label: 'Project' },
		{ key: 'unresolved', label: 'Unresolved', number: true },
		{ key: 'logs', label: 'Logs recorded', wideOnly: true },
		{ key: 'size', label: 'Size', number: true },
		{ key: 'received', label: 'Last received', wideOnly: true },
		{ key: 'status', label: 'Status' },
		{ key: 'actions', label: 'Actions', actions: true }
	];

	const canAdminister = $derived(session.current.can_administer);
	// The sizes come after the list: the storage card and the sizes show their loading meanwhile.
	const sizes = new Pending(() => data.storage);
	const storage = $derived(sizes.value);
	const usage = $derived(new Map((storage?.projects ?? []).map((part) => [part.id, part])));
	const colors = $derived(session.current.project_colors ?? {});
	const segments = $derived(storage ? usageSegments(storage, (name) => colors[name]) : []);
	const droppedAll = $derived(storage ? droppedTotals(storage) : []);
	const droppedAllLine = $derived(
		droppedSince(droppedAcross(data.projects)) ?? droppedSummary(droppedAll)
	);

	// Paused: what the project's apps send is answered but not stored.
	async function setActive(project: Project, active: boolean) {
		await post('set_project_active', { project: String(project.id), active });
		toast.show(
			active ? `Recording ${project.name} again.` : `${project.name} paused: nothing is stored.`
		);
		void invalidateAll();
	}

	async function remove(project: Project) {
		await deleteProject(project.id);
		// The delete is done: a failed reload of the list is not a failed delete.
		void invalidateAll();
	}

	// Rename and recolor in one dialog; the server checks both (a refused value stays in the
	// dialog with its problem).
	type DroppedRow = { kind: string; count: number; reason: string; reason_text: string };
	type DroppedColumn = TableColumn<'what' | 'why' | 'count'>;

	// The project whose dropped data the dialog shows.
	let droppedOf: { name: string; rows: DroppedRow[] } | undefined = $state();
	let droppedOpen = $state(false);

	// What each reason means, from docs/ui.md.
	const reasonHelp: Record<string, string> = help.fields.Dropped;

	const droppedColumns: DroppedColumn[] = [
		{ key: 'what', label: 'What' },
		{ key: 'why', label: 'Why' },
		{ key: 'count', label: 'Count', number: true }
	];

	let editing: Project | undefined = $state();
	let editOpen = $state(false);
	let newName = $state('');
	let newColor = $state('');
	const editForm = new FormState(() => ({ name: newName.trim(), color: newColor }));

	function startEdit(project: Project) {
		editing = project;
		newName = project.name;
		newColor = colors[project.name] ?? '';
		editForm.reset();
		editOpen = true;
	}

	async function saveEdit() {
		if (!editing) return;

		await post('update_project', {
			project: String(editing.id),
			name: newName.trim(),
			color: newColor
		});
		toast.show('Project saved.');
		// Saved: a failed reload of the list is not a failed save.
		void invalidateAll();
	}

	function menuOf(project: Project): MenuItem[] {
		const id = project.id;
		const items: MenuItem[] = [];

		items.push({ label: 'Rename', icon: 'edit', action: () => startEdit(project) });

		items.push({
			label: 'Show installation code',
			icon: 'code',
			href: resolve('/(app)/projects/[id=projectId]/setup', { id })
		});

		items.push({
			label: 'Settings',
			icon: 'settings',
			href: resolve('/(app)/projects/[id=projectId]', { id }),
			separatorBefore: true
		});

		items.push({
			label: 'Logs',
			icon: 'logs',
			href: withQuery(resolve('/(app)/logs'), { project: project.name })
		});

		items.push(
			project.paused
				? { label: 'Resume recording', icon: 'resume', action: () => setActive(project, true) }
				: {
						label: 'Pause recording',
						icon: 'pause',
						confirm: pauseConfirmation(project.name),
						action: () => setActive(project, false)
					}
		);

		if (canAdminister) {
			items.push({
				label: 'Delete',
				icon: 'delete',
				danger: true,
				separatorBefore: true,
				confirm: deleteConfirmation(project.name),
				action: () => remove(project)
			});
		}

		return items;
	}
</script>

<PageHeading title="Projects">
	{#snippet actions()}
		<Button icon="history" href={resolve('/(app)/projects/cleanups')}>Cleanup history</Button>
		<Button variant="primary" icon="add" href={resolve('/(app)/projects/new')}>Add project</Button>
	{/snippet}
</PageHeading>

<Card title="Storage">
	{#if sizes.failure}
		<Notice tone="error">{errorMessage(sizes.failure, 'The sizes could not load.')}</Notice>
	{:else if !storage}
		<div class="flex flex-col gap-3" role="status" aria-label="Loading the sizes">
			<Skeleton class="h-5 w-48" />
			<Skeleton class="h-3 w-full max-w-md" />
			<Skeleton lines={2} />
		</div>
	{:else}
		<p>
			Database: <b>{storage.used}</b>{#if storage.limit}{` of ${storage.limit}`}
				<span class="text-muted">
					({sharePercent(storage.used_bytes, storage.limit_bytes ?? 0)})
				</span>{/if}
		</p>
		{#if segments.length}
			<UsageBar
				{segments}
				label={`${segments.map((segment) => segment.label).join(', ')}${storage.limit ? ` of ${storage.limit}` : ''}`}
			/>
			<p class="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs">
				{#each partsBySize(storage) as part (part.id)}
					{#if part.bytes > 0}
						<span class="flex items-center gap-1">
							<Badge
								tone="project"
								label={part.name}
								href={withQuery(resolve('/(app)/issues'), { project: part.name })}
								title="Issues of {part.name}"
							/>{[part.size, errorsKept(part.oldest)].filter(Boolean).join(' · ')}
						</span>
					{/if}
				{/each}
				<span class="text-muted">other {storage.other}</span>
			</p>
		{:else if storage.limit}
			<UsageBar percent={storage.percent ?? 0} label="Database size against MAX_DATABASE_SIZE" />
		{/if}
		<div class="flex flex-col gap-1">
			<p class="text-xs text-muted">
				Files on disk: {storage.files}, with deleted data until it is compacted and envelopes
				waiting to be stored.
			</p>
			<p class="text-xs text-muted">
				{#if storage.counting}
					Counting what each project holds…
				{/if}
				{#if storage.limit}
					At {storage.cleanup_start_percent}% of the limit the least useful data is deleted until
					the database holds {storage.cleanup_stop_percent}%: old logs first, errors last.
				{:else}
					Nothing is deleted: the limit is off.
				{/if}
				<code>MAX_DATABASE_SIZE</code>
				<Hint text={help.settings.MAX_DATABASE_SIZE} />
			</p>
		</div>
		{#if droppedAllLine}
			<p class="text-xs">
				{#if droppedAll.length}
					<Button
						variant="link"
						popup="dialog"
						onclick={() => {
							droppedOf = { name: 'all projects', rows: droppedAll };
							droppedOpen = true;
						}}
					>
						{droppedAllLine} in all projects
					</Button>
				{:else}
					<span class="text-muted">{droppedAllLine} in all projects</span>
				{/if}
			</p>
		{/if}
	{/if}
</Card>

<Table
	{columns}
	rows={storage ? bySize(data.projects, storage) : data.projects}
	rowKey={(project: Project) => project.id}
	label="Projects"
	busy={sizes.loading}
>
	{#snippet cell(project: Project, column: ProjectColumn)}
		{@const part = usage.get(project.id)}
		{@const dropped = droppedLine(project.dropped, part?.dropped)}
		{#if column.key === 'project'}
			<Badge
				tone="project"
				label={project.name}
				href={resolve('/(app)/projects/[id=projectId]', { id: project.id })}
				title={`Settings of ${project.name}`}
			/>
			<div class="text-xs text-muted">#{project.id}</div>
			{#if dropped}
				<div class="text-xs">
					{#if part?.dropped?.length}
						<Button
							variant="link"
							popup="dialog"
							onclick={() => {
								droppedOf = { name: project.name, rows: part?.dropped ?? [] };
								droppedOpen = true;
							}}
						>
							{dropped}
						</Button>
					{:else}
						<span class="text-muted">{dropped}</span>
					{/if}
				</div>
			{/if}
		{:else if column.key === 'unresolved'}
			<Button variant="link" href={withQuery(resolve('/(app)/issues'), { project: project.name })}>
				{project.unresolved_issues}
			</Button>
		{:else if column.key === 'logs'}
			<span class="text-xs"><LevelSummary kind="log" chosen={project.log_levels ?? []} /></span>
		{:else if column.key === 'size'}
			{#if !storage}
				<span class="text-muted">…</span>
			{:else if storage.counting}
				<span class="text-xs text-muted">counting…</span>
			{:else}
				{part?.size ?? '—'}
			{/if}
		{:else if column.key === 'received'}
			{#if !storage}
				<span class="text-muted">…</span>
			{:else if part?.last_received}
				<Time at={part.last_received} />
			{:else}
				<span class="text-xs text-muted">nothing yet</span>
			{/if}
		{:else if column.key === 'status'}
			{#if project.paused}
				<StatusText tone="muted">Paused</StatusText>
			{:else}
				<StatusText tone="success">Active</StatusText>
			{/if}
		{:else}
			<RowMenu label="Actions for {project.name}" items={menuOf(project)} />
		{/if}
	{/snippet}
	{#snippet empty()}
		No projects yet. Add one for each service that sends errors.
	{/snippet}
</Table>

<FormDialog title="Edit project" bind:open={editOpen} form={editForm} save={saveEdit}>
	<ProjectNameField bind:value={newName} error={editForm.fields.name} />
	<ColorField bind:value={newColor} name={newName.trim()} error={editForm.fields.color} />
</FormDialog>

<Dialog title="Dropped by {droppedOf?.name ?? ''} in the last 24 hours" bind:open={droppedOpen}>
	<p class="mb-3 text-sm text-muted">{help.fields.Projects['Dropped by reason']}</p>
	<Table
		columns={droppedColumns}
		rows={droppedOf?.rows ?? []}
		rowKey={(row: DroppedRow) => `${row.kind}/${row.reason}`}
		label="Dropped data"
		compact
	>
		{#snippet cell(row: DroppedRow, column: DroppedColumn)}
			{#if column.key === 'what'}
				{row.kind}
			{:else if column.key === 'why'}
				{row.reason_text}
				<Hint text={reasonHelp[row.reason_text] ?? ''} />
			{:else}
				{row.count.toLocaleString('en-US')}
			{/if}
		{/snippet}
	</Table>
</Dialog>
