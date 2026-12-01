import { get } from '#lib/api/client.ts';
import { loads } from '#lib/deferred.ts';

// Admins only: for other roles list_users answers 403, the no-access page. Every user comes in
// one page.
export const load = loads(() => ({ users: get('list_users') }));
