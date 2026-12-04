import { reader } from '#lib/api/client.ts';
import { loads } from '#lib/deferred.ts';
import type { PageLoadEvent } from './$types';

/** Read again while the page waits for the project's first data (app:project-setup). */
export const load = loads(({ params, depends, fetch }: PageLoadEvent) => {
	depends('app:project-setup');

	return { setup: reader(fetch).get('get_project_setup', { project: params.id }) };
});
