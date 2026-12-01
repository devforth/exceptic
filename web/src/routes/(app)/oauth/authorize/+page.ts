import { ApiError, send } from '#lib/api/client.ts';
import { deferred } from '#lib/deferred.ts';
import type { PageLoadEvent } from './$types';

/**
 * An agent's sign-in: the server checks its request (the query as the agent sent it) and gives
 * the form token of this session for exactly this request. A refused request shows its reason;
 * the browser is never sent back to an unchecked redirect_uri.
 */
export const load = deferred(async ({ url }: PageLoadEvent) => {
	const query = url.search.slice(1);

	try {
		return { query, request: await send('authorization_request', { query }), refused: undefined };
	} catch (failure) {
		if (failure instanceof ApiError && failure.status === 400) {
			return { query, request: undefined, refused: failure.message };
		}

		throw failure;
	}
});
