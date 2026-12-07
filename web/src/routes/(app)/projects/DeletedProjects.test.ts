import { render, screen, waitFor, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { ApiError } from '#lib/api/client.ts';
import { session, type Session } from '#lib/session.svelte.ts';
import DeletedProjects from './DeletedProjects.svelte';
import type { DeletedProject } from './deletedProjects.ts';

const api = vi.hoisted(() => ({ post: vi.fn() }));

vi.mock('$app/navigation', () => ({ invalidateAll: () => Promise.resolve() }));
vi.mock('#lib/api/client.ts', async (actual) => ({
	...(await actual<typeof import('#lib/api/client.ts')>()),
	post: api.post
}));

const billing: DeletedProject = {
	id: 12345678,
	name: 'billing',
	label: 'billing (deleted)',
	color: '#2563eb',
	deleted_at: '2026-12-01T12:00:00Z',
	purge_at: '2026-12-31T12:00:00Z',
	size_bytes: 2048,
	size: '2.0 KB'
};

function viewAs(canAdminister: boolean) {
	session.set(() => ({ can_administer: canAdminister, project_colors: {} }) as unknown as Session);
}

const dialogs = () => [...document.querySelectorAll('dialog')];

async function confirmRestore(user: ReturnType<typeof userEvent.setup>) {
	await user.click(screen.getByRole('button', { name: 'Restore' }));
	const question = dialogs().find((dialog) => dialog.open)!;

	await user.click(within(question).getByRole('button', { name: 'Restore' }));
}

describe('DeletedProjects', () => {
	it('shows nothing to a user who does not administer, nor without deleted projects', () => {
		viewAs(false);
		render(DeletedProjects, { projects: [billing] });
		expect(screen.queryByText('Deleted projects')).toBeNull();

		viewAs(true);
		render(DeletedProjects, { projects: [] });
		expect(screen.queryByText('Deleted projects')).toBeNull();
	});

	it('restores a project after asking', async () => {
		const user = userEvent.setup();

		viewAs(true);
		api.post.mockReset().mockResolvedValue({ done: 'restored project billing' });
		render(DeletedProjects, { projects: [billing] });

		expect(screen.getByText('billing (deleted)').tagName).toBe('SPAN');
		await confirmRestore(user);
		await waitFor(() =>
			expect(api.post).toHaveBeenCalledWith('restore_project', { project: '12345678' })
		);
	});

	it('asks for a new name when another project took it, and sends it', async () => {
		const user = userEvent.setup();
		const taken = 'A project took this name meanwhile: choose another.';

		viewAs(true);
		api.post
			.mockReset()
			.mockRejectedValueOnce(new ApiError(409, 'refused', { fields: { name: taken } }))
			.mockResolvedValueOnce({ done: 'restored project billing-old' });
		render(DeletedProjects, { projects: [billing] });

		await confirmRestore(user);
		await waitFor(() => expect(screen.getByText(taken)).toBeTruthy());

		const nameDialog = dialogs().find((dialog) => dialog.open)!;

		await user.type(within(nameDialog).getByLabelText(/^Name/), 'billing-old{Enter}');
		await waitFor(() =>
			expect(api.post).toHaveBeenLastCalledWith('restore_project', {
				project: '12345678',
				name: 'billing-old'
			})
		);
		await waitFor(() => expect(nameDialog.open).toBe(false));
	});
});
