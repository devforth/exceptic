import { get } from '#lib/api/client.ts';
import { loads } from '#lib/deferred.ts';

export const load = loads(() => ({ history: get('list_cleanups') }));
