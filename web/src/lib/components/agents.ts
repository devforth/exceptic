// The types of AgentsTable, for the pages that give it rows.
import type { Out } from '#lib/api/client.ts';

/** A connected agent of list_agents. */
export type Agent = NonNullable<Out<'list_agents'>['agents']>[number];
