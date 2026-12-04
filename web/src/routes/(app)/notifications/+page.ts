import { reader } from '#lib/api/client.ts';
import { loads } from '#lib/deferred.ts';
import type { PageLoadEvent } from './$types';

// Every connection comes in one page.
export const load = loads(({ fetch }: PageLoadEvent) => ({
	connections: reader(fetch).get('list_connections')
}));
