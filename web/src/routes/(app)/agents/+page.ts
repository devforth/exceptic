import { get } from '#lib/api/client.ts';
import { loads } from '#lib/deferred.ts';

/** How to connect an agent, and the viewer's own connected apps. */
export const load = loads(() => ({ setup: get('get_mcp_setup'), agents: get('list_agents') }));
