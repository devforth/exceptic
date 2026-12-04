import { reader } from '#lib/api/client.ts';
import { deferred } from '#lib/deferred.ts';
import { pagedList, readPaging } from '#lib/filters.ts';
import type { PageLoadEvent } from './$types';
import { auditChoices, auditInput, readAuditFilters } from './audit.ts';

export const load = deferred(async ({ url, fetch }: PageLoadEvent) => {
	const { get, listAll } = reader(fetch);
	const params = url.searchParams;
	// The users the viewer sees (their names); hidden ones show in the log as Admin or User. The
	// filters offer only what some entry has (list_audit_choices).
	const [projects, listed, present] = await Promise.all([
		listAll('list_projects'),
		get('list_users'),
		get('list_audit_choices')
	]);
	const filters = readAuditFilters(params, projects);
	const input = auditInput(filters);
	const paging = readPaging(params);
	// The count and the rows load after the page shows: a search can take a while.
	const results = pagedList(
		paging,
		() => get('count_audit', input),
		(window) => get('list_audit', { ...input, ...window })
	);

	const users = (listed.items ?? []).map(({ user }) => ({
		id: user.id,
		name: user.display_name,
		email: user.email
	}));

	return {
		filters,
		choices: auditChoices(
			present,
			filters,
			projects.map((project) => project.name),
			users.map((user) => user.id)
		),
		users,
		perPage: paging.perPage,
		results
	};
});
