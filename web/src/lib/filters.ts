// The filters of a list in its address: ?project=a&project=b&level=error&query=…&from=…&to=…
// &page=2&per_page=50. Only known values are kept, so an address edited by hand still works;
// a change of a filter starts again from the first page.
import type { ProjectRef } from '#lib/components/projectsChoice.ts';
import { addDays, dayStart } from '#lib/components/dates.ts';

export const perPageChoices = [20, 50, 100] as const;
const defaultPerPage = 20;
const maxSearch = 200;

export type Paging = { page: number; perPage: number };

export function readPaging(params: URLSearchParams): Paging {
	const page = Number.parseInt(params.get('page') ?? '', 10);
	const perPage = Number.parseInt(params.get('per_page') ?? '', 10);

	return {
		page: Number.isFinite(page) && page > 1 ? page : 1,
		perPage: (perPageChoices as readonly number[]).includes(perPage) ? perPage : defaultPerPage
	};
}

/** The page to show of total rows: a page past the end (after a filter or a delete) is the last. */
export function pageWithin(paging: Paging, total: number): number {
	return Math.min(paging.page, Math.max(1, Math.ceil(total / paging.perPage)));
}

/** A list page as it shows: the rows of its page, the count of all (more: past the server's
 * limit) and the page, which a page past the end makes the last one. */
export type PagedList<Row> = { rows: Row[]; total: number; more: boolean; page: number };

/** Reads a list page: the count first, then the rows of the page within it (none asked for when
 * it found none). The list's cursor is an offset. */
export async function pagedList<Row>(
	paging: Paging,
	count: () => Promise<{ count: number; more?: boolean | null }>,
	list: (window: { limit: number; cursor: string }) => Promise<{ items?: Row[] | null }>
): Promise<PagedList<Row>> {
	const counted = await count();
	const page = pageWithin(paging, counted.count);
	const window = { limit: paging.perPage, cursor: String((page - 1) * paging.perPage) };
	const rows = counted.count === 0 ? [] : ((await list(window)).items ?? []);

	return { rows, total: counted.count, more: counted.more ?? false, page };
}

/** The values a filter offers: those some record has and the chosen ones, in the known order. */
export function offered<Value extends string>(
	known: readonly Value[],
	present: readonly string[] | null | undefined,
	chosen: readonly string[]
): Value[] {
	return known.filter((value) => (present ?? []).includes(value) || chosen.includes(value));
}

/** What a list's Projects and Levels filters offer, by `offered`. */
export function filterChoices<Level extends string>(
	projects: readonly { name: string }[],
	present: { projects?: readonly string[] | null; levels?: readonly string[] | null },
	levels: readonly Level[],
	chosen: { project: readonly string[]; level: readonly string[] }
): { projectNames: string[]; levelChoices: Level[] } {
	return {
		projectNames: offered(
			[...projects.map((project) => project.name), ...deletedNames(projects, present.projects)],
			present.projects,
			chosen.project
		),
		levelChoices: offered(levels, present.levels, chosen.level)
	};
}

/** The values of a list parameter as the address gives them, repeated or comma-separated. */
export function readListed(params: URLSearchParams, name: string): string[] {
	return params
		.getAll(name)
		.flatMap((value) => value.split(','))
		.filter(Boolean);
}

/** The values of a list parameter that are among the known ones, in the known order. */
export function readChoices<Value extends string>(
	params: URLSearchParams,
	name: string,
	known: readonly Value[]
): Value[] {
	const given = readListed(params, name);

	return known.filter((value) => given.includes(value));
}

/** The values of a list parameter (?user=a&user=b or a,b), each once, in the order given. */
export function readList(params: URLSearchParams, name: string): string[] {
	return [
		...new Set(
			readListed(params, name)
				.map((value) => value.trim())
				.filter(Boolean)
		)
	];
}

/** The projects of a list parameter, given by name or id, as names in the projects' order. */
export function readProjects(
	params: URLSearchParams,
	projects: readonly ProjectRef[],
	deleted: readonly string[] = []
): string[] {
	const given = readListed(params, 'project');

	return [
		...projects
			.filter((project) => given.includes(project.name) || given.includes(String(project.id)))
			.map((project) => project.name),
		...deleted.filter((name) => given.includes(name))
	];
}

/** The projects some record has that the viewer's list lacks: deleted ones, "name (deleted)". */
export function deletedNames(
	projects: readonly { name: string }[],
	present: readonly string[] | null | undefined
): string[] {
	const live = new Set(projects.map((project) => project.name));

	return (present ?? []).filter((name) => !live.has(name));
}

/** A parameter of one value among the known ones; empty when it is not one. */
export function readChoice<Value extends string>(
	params: URLSearchParams,
	name: string,
	known: readonly Value[]
): Value | '' {
	const value = params.get(name) ?? '';

	return known.find((choice) => choice === value) ?? '';
}

/** A text parameter, trimmed and capped. */
export function readText(params: URLSearchParams, name: string): string {
	return (params.get(name) ?? '').trim().slice(0, maxSearch);
}

const isDay = (value: string) =>
	/^\d{4}-\d{2}-\d{2}$/.test(value) && !Number.isNaN(Date.parse(value));

/** UTC days, both included; a reversed range is swapped. */
export function readDays(params: URLSearchParams): { from: string; to: string } {
	let from = params.get('from') ?? '';
	let to = params.get('to') ?? '';

	from = isDay(from) ? from : '';
	to = isDay(to) ? to : '';

	return from && to && from > to ? { from: to, to: from } : { from, to };
}

/** The days as the times the API filters on: since the first day, until after the last. */
export function dayRange(from: string, to: string): { since?: string; until?: string } {
	const range: { since?: string; until?: string } = {};

	if (from) range.since = dayStart(from);
	if (to) range.until = dayStart(addDays(to, 1));

	return range;
}

export type Change = Record<string, string | readonly string[] | null>;

/** An address: a URL, or SvelteKit's page.url. */
export type Address = { pathname: string; search: string };

/**
 * The address with some parameters changed (null or empty removes one). Unless only the
 * page changes, it starts again from the first page.
 */
export function changed(url: Address, change: Change): string {
	const params = new URLSearchParams(url.search);

	if (!('page' in change)) {
		params.delete('page');
	}

	for (const [name, value] of Object.entries(change)) {
		params.delete(name);

		for (const item of value === null ? [] : typeof value === 'string' ? [value] : value) {
			if (item !== '') params.append(name, item);
		}
	}

	const query = params.toString();

	return url.pathname + (query ? `?${query}` : '');
}

/** The address of a list's page; the first page is not written. */
export function pageAddress(url: Address, number: number): string {
	return changed(url, { page: number > 1 ? String(number) : null });
}

/** Every filter removed; the page size stays. */
export function cleared(url: Address): string {
	const perPage = new URLSearchParams(url.search).get('per_page');

	return url.pathname + (perPage ? `?per_page=${encodeURIComponent(perPage)}` : '');
}
