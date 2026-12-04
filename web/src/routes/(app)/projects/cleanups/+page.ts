import { reader } from '#lib/api/client.ts';
import { loads } from '#lib/deferred.ts';
import type { PageLoadEvent } from './$types';

export const load = loads(({ fetch }: PageLoadEvent) => ({
	history: reader(fetch).get('list_cleanups')
}));
