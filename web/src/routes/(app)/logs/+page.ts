import { levels } from '#lib/api/catalog.gen.ts';
import { reader } from '#lib/api/client.ts';
import {
	dayRange,
	deletedNames,
	filterChoices,
	pageWithin,
	readChoices,
	readDays,
	readListed,
	readPaging,
	readProjects,
	readText
} from '#lib/filters.ts';
import type { PageLoadEvent } from './$types';
import { listPage, stoppedList } from './logs.ts';

// Nothing awaited: the heading and the filters, read from the address, show at once; the
// filters' choices and the rows come after, the table loading meanwhile.
export const load = ({ url, fetch }: PageLoadEvent) => {
	const { get, listAll } = reader(fetch);
	const params = url.searchParams;
	const filters = {
		project: readListed(params, 'project'),
		level: readChoices(params, 'level', levels.log),
		query: readText(params, 'query'),
		traceId: readText(params, 'trace_id'),
		...readDays(params)
	};
	const paging = readPaging(params);
	const projects = listAll('list_projects');
	const withLogs = get('list_log_projects');
	// The filters offer the projects and levels some log has (deleted ones too), and whatever the
	// address chose.
	const choices = Promise.all([projects, get('list_log_levels'), withLogs]).then(
		([projects, present, withLogs]) =>
			filterChoices(projects, { projects: withLogs.projects, levels: present.levels }, levels.log, {
				project: readProjects(params, projects, deletedNames(projects, withLogs.projects)),
				level: filters.level
			})
	);
	// The count, then the rows it found: a text search can take a while.
	const results = Promise.all([projects, withLogs]).then(async ([projects, withLogs]) => {
		const input = {
			project: readProjects(params, projects, deletedNames(projects, withLogs.projects)),
			level: filters.level,
			query: filters.query || undefined,
			trace_id: filters.traceId || undefined,
			...dayRange(filters.from, filters.to)
		};
		const count = await get('count_logs', input);
		const page = pageWithin(paging, count.count);
		const listed = listPage(count, page, paging.perPage);
		const logs = listed ? await get('list_logs', { ...input, ...listed }) : undefined;

		return { count, page, logs: logs?.items ?? [], listStopped: stoppedList(logs) };
	});

	choices.catch(() => {});
	results.catch(() => {});

	return { filters, perPage: paging.perPage, choices, results };
};
