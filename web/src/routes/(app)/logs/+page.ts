import { levels } from '#lib/api/catalog.gen.ts';
import { get, listAll } from '#lib/api/client.ts';
import { deferred } from '#lib/deferred.ts';
import {
	dayRange,
	offered,
	pageWithin,
	readChoices,
	readDays,
	readPaging,
	readProjects,
	readText
} from '#lib/filters.ts';
import type { PageLoadEvent } from './$types';
import { listPage, stoppedList } from './logs.ts';

export const load = deferred(async ({ url }: PageLoadEvent) => {
	const params = url.searchParams;
	// The filters offer the projects and levels some log has, and whatever the address chose.
	const [projects, present, withLogs] = await Promise.all([
		listAll('list_projects'),
		get('list_log_levels'),
		get('list_log_projects')
	]);
	const filters = {
		project: readProjects(params, projects),
		level: readChoices(params, 'level', levels.log),
		query: readText(params, 'query'),
		traceId: readText(params, 'trace_id'),
		...readDays(params)
	};
	const input = {
		project: filters.project,
		level: filters.level,
		query: filters.query || undefined,
		trace_id: filters.traceId || undefined,
		...dayRange(filters.from, filters.to)
	};
	const paging = readPaging(params);
	// The count and the rows load after the page shows: a text search can take a while.
	const results = (async () => {
		const count = await get('count_logs', input);
		const page = pageWithin(paging, count.count);
		// The list reads only what the count found: none when it found nothing.
		const listed = listPage(count, page, paging.perPage);
		const logs = listed ? await get('list_logs', { ...input, ...listed }) : undefined;

		return { count, page, logs: logs?.items ?? [], listStopped: stoppedList(logs) };
	})();

	return {
		filters,
		projectNames: offered(
			projects.map((project) => project.name),
			withLogs.projects,
			filters.project
		),
		levelChoices: offered(levels.log, present.levels, filters.level),
		perPage: paging.perPage,
		results
	};
});
