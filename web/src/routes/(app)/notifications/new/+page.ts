import { loads } from '#lib/deferred.ts';
import { connectionFormRequests } from '#lib/notifications.ts';

export const load = loads(() => connectionFormRequests());
