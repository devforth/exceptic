import { send } from '#lib/api/client.ts';
import { deferred } from '#lib/deferred.ts';
import type { PageLoadEvent } from './$types';

/** The login has no session yet: what it shows comes from login_state. */
export const load = deferred(async ({ url }: PageLoadEvent) => {
	const state = await send('login_state', { next: url.searchParams.get('next') ?? '' });

	// Logged in already: on to the page asked for.
	if (state.redirect) {
		location.replace(state.redirect);

		return new Promise<never>(() => {});
	}

	return { state };
});
