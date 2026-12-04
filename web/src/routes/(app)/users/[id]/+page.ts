import { reader } from '#lib/api/client.ts';
import { loads } from '#lib/deferred.ts';
import type { PageLoadEvent } from './$types';

// The projects offered are the viewer's. An id of another shape and an unknown user get Not found
// from get_user, other roles the no-access page. One's own page goes to the account page (the
// page does that, from the session).
export const load = loads(({ params, fetch }: PageLoadEvent) => {
	const { get, listAll } = reader(fetch);

	return { managed: get('get_user', { user_id: params.id }), projects: listAll('list_projects') };
});
