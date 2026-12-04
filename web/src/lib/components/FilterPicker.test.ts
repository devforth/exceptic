import { render, screen } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { editPause } from '#lib/navigate.svelte.ts';
import FilterPicker from './FilterPicker.svelte';

const navigation = vi.hoisted(() => ({ goto: vi.fn(() => Promise.resolve()) }));
const state = vi.hoisted(() => ({ page: { url: new URL('http://localhost/logs') } }));

vi.mock('$app/navigation', () => ({ goto: navigation.goto }));
vi.mock('$app/state', () => ({ page: state.page }));

afterEach(() => {
	vi.useRealTimers();
});

describe('FilterPicker', () => {
	it('writes the choice into the list address under its kind', async () => {
		state.page.url = new URL('http://localhost/logs?level=error&page=3');
		render(FilterPicker, { kind: 'project', options: ['backend', 'frontend'], selected: [] });

		await userEvent.click(screen.getByText('All projects', { selector: 'summary' }));
		vi.useFakeTimers();
		await userEvent
			.setup({ advanceTimers: vi.advanceTimersByTime })
			.click(screen.getByRole('checkbox', { name: 'backend' }));

		expect(screen.getByText('Projects: 1')).toBeTruthy();
		vi.advanceTimersByTime(editPause);
		expect(navigation.goto).toHaveBeenLastCalledWith('/logs?level=error&project=backend', {
			reset: false,
			replace: false
		});
	});

	it('reports the choice instead with onchange', async () => {
		const onchange = vi.fn();

		render(FilterPicker, { kind: 'level', options: ['error', 'warning'], selected: [], onchange });
		await userEvent.click(screen.getByText('All levels', { selector: 'summary' }));
		await userEvent.click(screen.getByRole('checkbox', { name: 'error' }));

		expect(onchange).toHaveBeenLastCalledWith(['error']);
	});
});
