import { get, listAll } from '#lib/api/client.ts';
import { loads } from '#lib/deferred.ts';

export const load = loads(() => ({
	projects: listAll('list_projects'),
	storage: get('get_storage')
}));
