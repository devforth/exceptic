import { reader } from '#lib/api/client.ts';
import { loads } from '#lib/deferred.ts';
import { connectionFormRequests } from '#lib/notifications.ts';
import type { PageLoadEvent } from './$types';

export const load = loads(({ params, fetch }: PageLoadEvent) => {
	const api = reader(fetch);

	return {
		connection: api.get('get_connection', { connection_id: params.id }),
		...connectionFormRequests(api)
	};
});
