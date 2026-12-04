import { choices } from '#lib/api/catalog.gen.ts';
import { reader } from '#lib/api/client.ts';
import { deferred } from '#lib/deferred.ts';
import { pagedList, readChoice, readPaging } from '#lib/filters.ts';
import { waitingRetry } from '#lib/notifications.ts';
import type { PageLoadEvent } from './$types';

// ?connection=<id>&status=…&page=…&per_page=…: only a known connection and status are kept.
export const load = deferred(async ({ url, fetch }: PageLoadEvent) => {
	const { get } = reader(fetch);
	const params = url.searchParams;
	const connections = ((await get('list_connections')).items ?? []).map((connection) => ({
		id: connection.id,
		name: connection.name,
		waiting: waitingRetry(connection.delivery)
	}));
	const filters = {
		connection: readChoice(
			params,
			'connection',
			connections.map((connection) => connection.id)
		),
		status: readChoice(params, 'status', choices.list_deliveries.status)
	};
	const input = {
		connection_id: filters.connection || undefined,
		status: filters.status || undefined
	};
	const paging = readPaging(params);
	// The count and the rows load after the page shows.
	const results = pagedList(
		paging,
		() => get('count_deliveries', input),
		(window) => get('list_deliveries', { ...input, ...window })
	);

	return { connections, filters, perPage: paging.perPage, results };
});
