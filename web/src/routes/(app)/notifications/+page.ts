import { get } from '#lib/api/client.ts';
import { loads } from '#lib/deferred.ts';

// Every connection comes in one page.
export const load = loads(() => ({
	connections: get('list_connections')
}));
