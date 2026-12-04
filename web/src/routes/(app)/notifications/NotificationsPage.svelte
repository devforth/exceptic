<script lang="ts">
	import { reloadAfter } from '#lib/reload.ts';
	import { resolve } from '$app/paths';
	import { post, type Item } from '#lib/api/client.ts';
	import Button from '#lib/components/Button.svelte';
	import LevelSummary from '#lib/components/LevelSummary.svelte';
	import type { MenuItem } from '#lib/components/menu.ts';
	import PageHeading from '#lib/components/PageHeading.svelte';
	import ProjectsSummary from '#lib/components/ProjectsSummary.svelte';
	import RowMenu from '#lib/components/RowMenu.svelte';
	import StatusText from '#lib/components/StatusText.svelte';
	import Table from '#lib/components/Table.svelte';
	import type { TableColumn } from '#lib/components/table.ts';
	import Time from '#lib/components/Time.svelte';
	import { withQuery } from '#lib/nav.ts';
	import {
		connectionState,
		deleteConfirmation,
		pauseConnectionConfirmation,
		deleteConnection,
		deliveryHealth,
		retriedMessage,
		retryNow,
		shortError,
		typeLabel,
		waitingRetry
	} from '#lib/notifications.ts';
	import type { LoadedData } from '#lib/deferred.ts';
	import type { PageData } from './$types';

	let { data }: { data: LoadedData<PageData> } = $props();

	type Connection = Item<'list_connections'>;
	type ConnectionColumn = TableColumn<
		'name' | 'type' | 'destination' | 'projects' | 'levels' | 'delivery' | 'status' | 'actions'
	>;

	const columns: ConnectionColumn[] = [
		{ key: 'name', label: 'Name' },
		{ key: 'type', label: 'Type', wideOnly: true },
		{ key: 'destination', label: 'Destination' },
		{ key: 'projects', label: 'Projects', wideOnly: true },
		{ key: 'levels', label: 'Levels', wideOnly: true },
		{ key: 'delivery', label: 'Delivery' },
		{ key: 'status', label: 'Status' },
		{ key: 'actions', label: 'Actions', actions: true }
	];

	const page = (connection: Connection) =>
		resolve('/(app)/notifications/[id=connectionId]', { id: connection.id });
	const log = (connection: Connection) =>
		withQuery(resolve('/(app)/notifications/log'), { connection: connection.id });

	async function setActive(connection: Connection, active: boolean) {
		await post('set_connection_active', { connection_id: connection.id, active });
		reloadAfter(active ? 'Connection activated.' : 'Connection deactivated.');
	}

	function menuOf(connection: Connection): MenuItem[] {
		const items: MenuItem[] = [{ label: 'Edit', icon: 'edit', href: page(connection) }];
		const waiting = waitingRetry(connection.delivery);

		if (waiting > 0) {
			items.push({
				label: `Retry now (${waiting})`,
				icon: 'retry',
				separatorBefore: true,
				action: async () => {
					await retryNow([connection.id]);
					reloadAfter(retriedMessage);
				}
			});
		}

		if (connection.active) {
			items.push({
				label: 'Pause notifications',
				icon: 'pause',
				separatorBefore: waiting === 0,
				confirm: pauseConnectionConfirmation(connection.name),
				action: () => setActive(connection, false)
			});
		} else if (connection.confirmed) {
			items.push({
				label: 'Resume notifications',
				icon: 'resume',
				separatorBefore: waiting === 0,
				action: () => setActive(connection, true)
			});
		}

		items.push({
			label: 'Delete',
			icon: 'delete',
			danger: true,
			separatorBefore: true,
			confirm: deleteConfirmation(connection.name),
			action: async () => {
				await deleteConnection(connection.id);
				reloadAfter();
			}
		});

		return items;
	}
</script>

<PageHeading title="Notifications">
	{#snippet actions()}
		<Button icon="logs" href={resolve('/(app)/notifications/log')}>Delivery log</Button>
		<Button variant="primary" icon="add" href={resolve('/(app)/notifications/new')}>
			Add connection
		</Button>
	{/snippet}
	{#snippet description()}
		New issues and regressions are sent to every active connection that has the project and the
		level selected.
	{/snippet}
</PageHeading>

<Table
	{columns}
	rows={data.connections.items ?? []}
	rowKey={(connection: Connection) => connection.id}
	label="Connections"
>
	{#snippet cell(connection: Connection, column: ConnectionColumn)}
		{#if column.key === 'name'}
			<Button variant="title" href={page(connection)}>{connection.name}</Button>
		{:else if column.key === 'type'}
			{typeLabel(connection.type)}
		{:else if column.key === 'destination'}
			<span class="text-muted">{connection.destination}</span>
		{:else if column.key === 'projects'}
			<ProjectsSummary
				all={connection.all_projects}
				names={connection.projects ?? []}
				ids={connection.project_ids ?? []}
				limit={5}
			/>
		{:else if column.key === 'levels'}
			<LevelSummary kind="event" chosen={connection.levels ?? []} />
		{:else if column.key === 'delivery'}
			{@const health = deliveryHealth(connection.delivery)}
			<div class="flex flex-col items-start gap-1 text-xs">
				{#if health.kind === 'failing'}
					<!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- resolved, with its query -->
					<a href={log(connection)} title={health.error} class="text-error">
						failing: {shortError(health.error)}
					</a>
				{:else if health.kind === 'sent'}
					<!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- resolved, with its query -->
					<a href={log(connection)} class="text-muted">ok · <Time at={health.at} /></a>
				{:else if health.kind === 'queued'}
					<span class="text-muted">{health.count} queued</span>
				{:else}
					<span class="text-muted">—</span>
				{/if}
			</div>
		{:else if column.key === 'status'}
			{@const state = connectionState(connection)}
			<StatusText tone={state.tone}>{state.label}</StatusText>
		{:else}
			<RowMenu label="Actions for {connection.name}" items={menuOf(connection)} />
		{/if}
	{/snippet}
	{#snippet empty()}No connections yet. Nothing is sent until you add one.{/snippet}
</Table>
