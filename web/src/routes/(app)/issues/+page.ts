import { levels } from '#lib/api/catalog.gen.ts';
import { reader } from '#lib/api/client.ts';
import { deferred } from '#lib/deferred.ts';
import { deletedNames, filterChoices, pagedList, readPaging } from '#lib/filters.ts';
import type { PageLoadEvent } from './$types';
import { issueInput, readIssueFilters } from './issues.ts';

export const load = deferred(async ({ url, fetch }: PageLoadEvent) => {
	const { get, listAll } = reader(fetch);
	const params = url.searchParams;
	// The filters offer the projects and levels some issue has (from the server's counts), and
	// whatever the address chose.
	const [projects, present, withIssues] = await Promise.all([
		listAll('list_projects'),
		get('list_issue_levels'),
		get('list_issue_projects')
	]);
	const filters = readIssueFilters(params, projects, deletedNames(projects, withIssues.projects));
	const input = issueInput(filters);
	const paging = readPaging(params);
	// The count and the rows load after the page shows: a text search can take a while.
	const results = pagedList(
		paging,
		() => get('count_issues', input),
		(window) => get('list_issues', { ...input, sort: filters.sort, ...window })
	);

	return {
		filters,
		...filterChoices(
			projects,
			{ projects: withIssues.projects, levels: present.levels },
			levels.event,
			filters
		),
		perPage: paging.perPage,
		results
	};
});
