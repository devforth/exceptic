import { reader } from '#lib/api/client.ts';
import { loads } from '#lib/deferred.ts';
import { connectionFormRequests } from '#lib/notifications.ts';
import type { PageLoadEvent } from './$types';

export const load = loads(({ fetch }: PageLoadEvent) => connectionFormRequests(reader(fetch)));
