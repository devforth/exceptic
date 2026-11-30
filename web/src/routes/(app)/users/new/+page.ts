import { listAll } from '#lib/api/client.ts';
import { loads } from '#lib/deferred.ts';

// The projects offered are the viewer's.
export const load = loads(() => ({ projects: listAll('list_projects') }));
