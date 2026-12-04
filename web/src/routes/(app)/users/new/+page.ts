import { reader } from '#lib/api/client.ts';
import { loads } from '#lib/deferred.ts';
import type { PageLoadEvent } from './$types';

// The projects offered are the viewer's.
export const load = loads(({ fetch }: PageLoadEvent) => ({
	projects: reader(fetch).listAll('list_projects')
}));
