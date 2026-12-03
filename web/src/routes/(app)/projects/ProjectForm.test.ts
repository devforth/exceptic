import { render, screen, waitFor } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import ProjectForm from './ProjectForm.svelte';

vi.mock('$app/paths', () => ({
	resolve: (route: string, params?: { id?: number }) =>
		route.replace('/(app)', '').replace('[id=projectId]', String(params?.id ?? ''))
}));

const budget = { used: '0 B', limit: '2.0 GB', limit_bytes: 2 << 30 };

function renderForm(save = vi.fn(() => Promise.resolve())) {
	render(ProjectForm, {
		id: 1,
		name: 'backend',
		initial: {
			color: '#2563eb',
			logLevels: ['fatal', 'error'],
			diskShare: 100,
			allowedOrigins: ''
		},
		budget,
		save
	});

	return save;
}

const saveButton = () => screen.getByRole('button', { name: 'Save' });
const inactive = () => saveButton().getAttribute('aria-disabled') === 'true';

describe('ProjectForm', () => {
	it('sends nothing until a value changes, and again once it is saved or undone', async () => {
		const user = userEvent.setup();
		const save = renderForm();

		expect(inactive()).toBe(true);
		expect(saveButton().title).toBe('Nothing changed');
		await user.click(saveButton());
		expect(save).not.toHaveBeenCalled();

		await user.click(screen.getByRole('checkbox', { name: 'warn' }));
		expect(inactive()).toBe(false);
		await user.click(screen.getByRole('checkbox', { name: 'warn' }));
		expect(inactive()).toBe(true);

		await user.click(screen.getByRole('checkbox', { name: 'warn' }));
		await user.click(saveButton());
		await waitFor(() => expect(save).toHaveBeenCalledTimes(1));
		expect(save).toHaveBeenCalledWith(
			{
				color: '#2563eb',
				logLevels: ['fatal', 'error', 'warn'],
				diskShare: 100,
				allowedOrigins: ''
			},
			'backend'
		);
		await waitFor(() => expect(inactive()).toBe(true));
		// The focus stays on the button it pressed.
		expect(document.activeElement).toBe(saveButton());
	});
});
