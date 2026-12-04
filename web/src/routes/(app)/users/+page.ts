import { reader } from '#lib/api/client.ts';
import { loads } from '#lib/deferred.ts';
import type { PageLoadEvent } from './$types';

// Admins only: for other roles list_users answers 403, the no-access page. Every user comes in
// one page.
export const load = loads(({ fetch }: PageLoadEvent) => ({
	users: reader(fetch).get('list_users')
}));
