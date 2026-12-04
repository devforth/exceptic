import { reader } from '#lib/api/client.ts';
import { deferred } from '#lib/deferred.ts';
import type { PageLoadEvent } from './$types';

// The sizes take longer (the oldest record of each project): the list shows without them.
export const load = deferred(async ({ fetch }: PageLoadEvent) => {
	const { get, listAll } = reader(fetch);
	const storage = get('get_storage');

	storage.catch(() => {});

	return { projects: await listAll('list_projects'), storage };
});
