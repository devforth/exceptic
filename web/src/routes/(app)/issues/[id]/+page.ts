import { reader } from '#lib/api/client.ts';
import { loads } from '#lib/deferred.ts';
import type { PageLoadEvent } from './$types';

// ?event= picks one of the issue's events; the latest by default.
export const load = loads(({ params, url, fetch }: PageLoadEvent) => ({
	details: reader(fetch).get('get_issue_details', {
		issue_id: params.id,
		event_id: url.searchParams.get('event') ?? undefined
	})
}));
