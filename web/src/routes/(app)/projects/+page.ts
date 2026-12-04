import { reader } from '#lib/api/client.ts';
import { deferred } from '#lib/deferred.ts';
import type { PageLoadEvent } from './$types';

// The sizes take longer (the oldest record of each project) and only admins see the deleted
// projects: the list shows without them.
export const load = deferred(async ({ fetch, parent }: PageLoadEvent) => {
	const { get, listAll } = reader(fetch);
	const storage = get('get_storage');
	const projects = listAll('list_projects');
	const deleted = parent().then(async ({ session }) =>
		(await session).can_administer ? ((await get('list_deleted_projects')).items ?? []) : []
	);

	storage.catch(() => {});
	deleted.catch(() => {});

	return { projects: await projects, storage, deleted };
});
