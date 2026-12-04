import { reader } from '#lib/api/client.ts';
import { loads } from '#lib/deferred.ts';
import type { PageLoadEvent } from './$types';

export const load = loads(({ fetch }: PageLoadEvent) => ({
	defaults: reader(fetch).get('get_project_defaults')
}));
