import { get } from '#lib/api/client.ts';
import { loads } from '#lib/deferred.ts';

export const load = loads(() => ({
	defaults: get('get_project_defaults'),
	storage: get('get_storage')
}));
