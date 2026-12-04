import { reader } from '#lib/api/client.ts';
import { loads } from '#lib/deferred.ts';
import type { PageLoadEvent } from './$types';

/** How to connect an agent, and the viewer's own connected apps. */
export const load = loads(({ fetch }: PageLoadEvent) => {
	const { get } = reader(fetch);

	return { setup: get('get_mcp_setup'), agents: get('list_agents') };
});
