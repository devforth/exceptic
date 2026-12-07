// The deleted projects on the Projects page: asking before a restore, restoring one, and the
// name problem when another project took its name meanwhile.
import { ApiError, post, type Item } from '#lib/api/client.ts';
import type { Confirmation } from '#lib/components/confirm.ts';

export type DeletedProject = Item<'list_deleted_projects'>;

/** Restores a project; name renames it when another project took its name. */
export type Restore = (project: DeletedProject, name?: string) => Promise<unknown>;

/** The question before a restore. */
export function restoreConfirmation(project: DeletedProject): Confirmation {
	return {
		title: 'Restore project',
		message: `Restore ${project.name} with its issues, events and logs? Its old DSN works again.`,
		confirmLabel: 'Restore',
		tone: 'primary'
	};
}

export const restoreProject: Restore = (project, name) =>
	post('restore_project', { project: String(project.id), ...(name ? { name } : {}) });

/** The name field's problem of a refused restore when another project took the name (409). */
export function takenName(failure: unknown): string | undefined {
	return failure instanceof ApiError && failure.status === 409 ? failure.fields?.name : undefined;
}

/** What a restore did: the project back, and its old DSN with it. */
export function restoredMessage(name: string): string {
	return `${name} restored. Its old DSN works again: reset it on the Installation page if it leaked.`;
}
