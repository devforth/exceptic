// What the project pages share: deleting a project, the input of its form and the palette.
import { deletedProjectKeepDays, limits, projectPalette } from '#lib/api/catalog.gen.ts';
import { post, type In, type Item, type Out } from '#lib/api/client.ts';
import type { Confirmation } from '#lib/components/confirm.ts';
import type { ProjectRef } from '#lib/components/projectsChoice.ts';
import type { StatusTone } from '#lib/components/status.ts';
import type { UsageSegment } from '#lib/components/usage.ts';
import type { IconName } from '#lib/icons.ts';
import { countOf, dayMs, shortDate } from '#lib/format.ts';
import { toast } from '#lib/toast.svelte.ts';

/** The question before deleting a project. */
export function deleteConfirmation(name: string): Confirmation {
	return {
		title: 'Delete project',
		message: `Delete the project ${name}? Its DSN stops working at once. Its issues, events and logs are kept ${deletedProjectKeepDays} days, when an admin can restore it, then deleted (sooner if the database fills up).`,
		confirmLabel: 'Delete'
	};
}

/** Deletes a project and says until when it can be restored. */
export async function deleteProject(id: number): Promise<void> {
	await post('delete_project', { project: String(id) });
	toast.show(
		`Project deleted: restorable for ${deletedProjectKeepDays} days under Deleted projects.`
	);
}

type ProjectInput = Omit<In<'update_project'>, 'project' | 'name'>;
type LogLevel = NonNullable<ProjectInput['log_levels']>[number];

/** What the project form holds; the name has a field of its own. */
export type ProjectFormValues = {
	color: string;
	logLevels: string[];
	diskShare: number;
	/** The allowed sites as typed: separated by commas, spaces or lines. */
	allowedOrigins: string;
};

/** The form's values of a stored project, or of get_project_defaults for a new one. */
export function projectFormValues(record: {
	shown_color: string;
	log_levels?: string[] | null;
	disk_share: number;
	allowed_origins?: string[] | null;
}): ProjectFormValues {
	return {
		color: record.shown_color,
		logLevels: record.log_levels ?? [],
		diskShare: record.disk_share,
		allowedOrigins: (record.allowed_origins ?? []).join(', ')
	};
}

/** The sites of an allowed-origins text: split at commas and white space, empty ones left out. */
export function originList(text: string): string[] {
	return text.split(/[\s,]+/).filter(Boolean);
}

/** Asked before pausing a project: its apps are answered but nothing is stored. */
export function pauseConfirmation(name: string): Confirmation {
	return {
		title: 'Pause recording',
		message: `Pause ${name}? Its apps are answered as usual, but no error or log is stored and nothing is notified until it is resumed.`,
		confirmLabel: 'Pause'
	};
}

/** Pauses or resumes a project and says so. Paused: what its apps send is answered but not stored. */
export async function setProjectActive(project: ProjectRef, active: boolean): Promise<void> {
	await post('set_project_active', { project: String(project.id), active });
	toast.show(
		active ? `Recording ${project.name} again.` : `${project.name} paused: nothing is stored.`
	);
}

/** A project's state as shown beside it. */
export function projectState(paused = false): { label: 'Paused' | 'Active'; tone: StatusTone } {
	return paused ? { label: 'Paused', tone: 'muted' } : { label: 'Active', tone: 'success' };
}

/** The action that switches a project's recording. */
export function pauseToggle(paused = false): { label: string; icon: IconName } {
	return paused
		? { label: 'Resume recording', icon: 'resume' }
		: { label: 'Pause recording', icon: 'pause' };
}

/** The server's rules of a project name (the generated limits). */
export const projectNameRules = {
	maxlength: limits.projectName,
	pattern: limits.projectNamePattern
};

/**
 * The input of create_project and update_project but the name: the whole form, levels as full
 * lists (an empty one records nothing; leaving them out would keep the stored ones).
 */
export function projectInput(values: ProjectFormValues): ProjectInput {
	return {
		color: values.color,
		// The checkboxes offer only the generated levels.
		log_levels: values.logLevels as LogLevel[],
		disk_share: values.diskShare,
		// The whole list: an empty one allows any site.
		allowed_origins: originList(values.allowedOrigins)
	};
}

/** The first palette color no project shows yet, or fallback when every one is taken. */
export function freeColor(taken: Iterable<string>, fallback: string): string {
	const used = new Set([...taken].map((color) => color.toLowerCase()));

	return projectPalette.find((entry) => !used.has(entry.color))?.color ?? fallback;
}

type Oldest = NonNullable<Out<'get_storage'>['projects']>[number]['oldest'];

/** Calendar days in the viewer's time zone from the day of `time` to the day of `now`. */
function daysBetween(time: Date, now: Date): number {
	const midnight = (date: Date) => Date.UTC(date.getFullYear(), date.getMonth(), date.getDate());

	return Math.max(0, Math.round((midnight(now) - midnight(time)) / dayMs));
}

/** An age in calendar days: "today", "1 day", "7 days". */
function ageText(days: number): string {
	return days === 0 ? 'today' : countOf(days, 'days');
}

/** How far back a project's records of each kind go: "since 10 Nov · 7 days", or none stored. */
export function keptFacts(
	oldest: Oldest | undefined,
	now = Date.now()
): { label: string; value: string; detail?: string }[] {
	const kinds: { label: string; key: keyof Oldest }[] = [
		{ label: 'Logs below error', key: 'logs_below_error' },
		{ label: 'Error logs', key: 'error_logs' },
		{ label: 'Errors', key: 'errors' }
	];

	return kinds.map(({ label, key }) => {
		const time = oldest?.[key];

		if (!time) return { label, value: 'none stored' };

		const days = daysBetween(new Date(time), new Date(now));
		const age = ageText(days);

		return { label, value: age, detail: `since ${shortDate(time, true)}` };
	});
}

/** How far back a project's errors go, for the storage card: "errors kept 7 days". */
export function errorsKept(oldest: Oldest | undefined, now = Date.now()): string | undefined {
	if (!oldest?.errors) return undefined;

	const days = daysBetween(new Date(oldest.errors), new Date(now));

	return `errors kept ${ageText(days)}`;
}

export type ProjectPart = NonNullable<Out<'get_storage'>['projects']>[number];

/** The budget a disk share is of: get_storage, or get_project_defaults for a new project. */
export type DiskBudget = Pick<Out<'get_storage'>, 'limit' | 'limit_bytes' | 'used'>;

/** The projects' parts of the database, the largest first: the storage bar and its legend. */
export function partsBySize(storage: Out<'get_storage'>): ProjectPart[] {
	return (storage.projects ?? []).toSorted((first, second) => second.bytes - first.bytes);
}

/** Projects by the data they hold, the largest first; those without a part last, as given. */
export function bySize<Project extends { id: number }>(
	projects: Project[],
	storage: Out<'get_storage'>
): Project[] {
	const bytes = new Map((storage.projects ?? []).map((part) => [part.id, part.bytes]));

	return projects.toSorted(
		(first, second) => (bytes.get(second.id) ?? -1) - (bytes.get(first.id) ?? -1)
	);
}

/**
 * The storage bar's segments: each project's part of the database in its color, then the rest,
 * in percent of the limit.
 */
export function usageSegments(
	storage: Out<'get_storage'>,
	colorOf: (name: string) => string | undefined
): UsageSegment[] {
	if (!storage.limit_bytes) return [];

	const percent = (bytes: number) => (bytes * 100) / storage.limit_bytes;
	const segments: UsageSegment[] = partsBySize(storage)
		.filter((project) => project.bytes > 0)
		.map((project) => ({
			label: `${project.name}: ${project.size}`,
			percent: percent(project.bytes),
			color: colorOf(project.name)
		}));

	if (storage.other_bytes > 0) {
		segments.push({ label: `Other: ${storage.other}`, percent: percent(storage.other_bytes) });
	}

	return segments;
}

type Dropped = NonNullable<NonNullable<Out<'get_storage'>['projects']>[number]['dropped']>;

/** What a project dropped in the last day, each kind in all: "Dropped in 24 h: 220,400 logs, 2,404 events". */
export function droppedSummary(dropped: Dropped | null | undefined): string | undefined {
	if (!dropped?.length) return undefined;

	const totals = new Map<string, number>();

	for (const { kind, count } of dropped) totals.set(kind, (totals.get(kind) ?? 0) + count);

	return `Dropped in 24 h: ${[...totals].map(([kind, count]) => countOf(count, kind)).join(', ')}`;
}

type DroppedTotal = NonNullable<Item<'list_projects'>['dropped']>;

/** The logs and events a project dropped since the first of them: "Dropped since 25 Nov: 220,400 logs, 2,404 events". */
export function droppedSince(dropped: DroppedTotal | null | undefined): string | undefined {
	const counts = [
		{ kind: 'logs', count: dropped?.logs ?? 0 },
		{ kind: 'events', count: dropped?.events ?? 0 }
	].filter(({ count }) => count > 0);

	if (!dropped || !counts.length) return undefined;

	return `Dropped since ${shortDate(dropped.since, true)}: ${counts.map(({ kind, count }) => countOf(count, kind)).join(', ')}`;
}

/** A project's line under its name: its total since the first drop, else the last day's (whole requests refused count only there). */
export function droppedLine(
	total: DroppedTotal | null | undefined,
	lastDay: Dropped | null | undefined
): string | undefined {
	return droppedSince(total) ?? droppedSummary(lastDay);
}

/** The totals of several projects as one, since the earliest of them. */
export function droppedAcross(
	projects: { dropped?: DroppedTotal | null }[]
): DroppedTotal | undefined {
	const totals = projects.flatMap((project) => (project.dropped ? [project.dropped] : []));

	if (!totals.length) return undefined;

	return totals.reduce((all, total) => ({
		logs: all.logs + total.logs,
		events: all.events + total.events,
		since: total.since < all.since ? total.since : all.since,
		last: total.last > all.last ? total.last : all.last
	}));
}

/** What every project dropped in the last day, by kind and reason, largest first. */
export function droppedTotals(storage: Out<'get_storage'>): Dropped {
	const totals = new Map<string, Dropped[number]>();

	for (const part of storage.projects ?? []) {
		for (const row of part.dropped ?? []) {
			const key = `${row.kind}/${row.reason}`;
			const total = totals.get(key);

			if (total) total.count += row.count;
			else totals.set(key, { ...row });
		}
	}

	return [...totals.values()].sort((a, b) => b.count - a.count);
}

/** The name of a palette color, or undefined for any other color. */
export function paletteName(color: string): string | undefined {
	return projectPalette.find((entry) => entry.color === color.toLowerCase())?.name;
}
