import { reader } from '#lib/api/client.ts';
import { loads } from '#lib/deferred.ts';
import type { PageLoadEvent } from './$types';

// A project outside the viewer's is 403, an unknown one 404.
export const load = loads(({ params, fetch }: PageLoadEvent) => {
	const { get } = reader(fetch);

	return {
		project: get('get_project', { project: String(params.id) }),
		storage: get('get_storage', { project: String(params.id) })
	};
});
