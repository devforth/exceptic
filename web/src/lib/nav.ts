// The menu of the app and the app's addresses that more than one page links to.
import { resolve } from '$app/paths';
import type { IconName } from './icons.ts';

/** An address with its query, encoded. */
export function withQuery(path: string, params: Record<string, string>): string {
	return `${path}?${new URLSearchParams(params).toString()}`;
}

/** The routes of the app that are in the menu. */
type AppRoute =
	| '/(app)/issues'
	| '/(app)/projects'
	| '/(app)/logs'
	| '/(app)/users'
	| '/(app)/notifications'
	| '/(app)/agents'
	| '/(app)/audit';

export type NavEntry = {
	id: string;
	label: string;
	title?: string;
	icon: IconName;
	/** The unresolved issues are counted on it. */
	countsUnresolved?: boolean;
	route: AppRoute;
};

export type NavGroup = { id: string; label: string; entries: NavEntry[] };

export const navGroups: NavGroup[] = [
	{
		id: 'monitoring',
		label: 'Monitoring',
		entries: [
			{
				id: 'issues',
				label: 'Issues',
				icon: 'issues',
				route: '/(app)/issues',
				countsUnresolved: true
			},
			{ id: 'logs', label: 'Logs', icon: 'logs', route: '/(app)/logs' },
			{ id: 'audit', label: 'Audit log', icon: 'audit', route: '/(app)/audit' }
		]
	},
	{
		id: 'settings',
		label: 'Settings',
		entries: [
			{ id: 'projects', label: 'Projects', icon: 'projects', route: '/(app)/projects' },
			{
				id: 'notifications',
				label: 'Notifications',
				icon: 'notifications',
				route: '/(app)/notifications'
			},
			{ id: 'users', label: 'Users', icon: 'users', route: '/(app)/users' }
		]
	}
];

/** The viewer's own items, over their account at the foot of the menu: their coding agents. */
export const accountEntries: NavEntry[] = [
	{
		id: 'mcp',
		label: 'MCP',
		title: 'MCP: connect a coding agent',
		icon: 'mcp',
		route: '/(app)/agents'
	}
];

/** A link in the path above a page's title. */
export type Crumb = { label: string; href: string };

/** The menu entry of that id as the first crumb of its pages. */
export function section(id: string): Crumb {
	const entry = [...navGroups.flatMap((group) => group.entries), ...accountEntries].find(
		(candidate) => candidate.id === id
	);

	if (!entry) throw new Error(`no menu entry ${id}`);

	return { label: entry.label, href: resolve(entry.route) };
}

/** The issue list with these filters. */
export function issuesWith(params: Record<string, string>): string {
	return withQuery(resolve('/(app)/issues'), params);
}

/** The logs of a project or of one request. */
export function logsWith(params: { project: string } | { trace_id: string }): string {
	return withQuery(resolve('/(app)/logs'), params);
}

/** An issue's page showing one of its events. */
export function issueEventHref(issueId: string, eventId: string): string {
	return withQuery(resolve('/(app)/issues/[id]', { id: issueId }), { event: eventId });
}
