import { get, listAll } from '#lib/api/client.ts';
import { deferred } from '#lib/deferred.ts';

// The sizes take longer (the oldest record of each project): the list shows without them.
export const load = deferred(async () => {
	const storage = get('get_storage');

	storage.catch(() => {});

	return { projects: await listAll('list_projects'), storage };
});
