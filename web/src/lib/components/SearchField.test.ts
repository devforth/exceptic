import { render, screen } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import SearchField from './SearchField.svelte';

const navigation = vi.hoisted(() => ({ goto: vi.fn(() => Promise.resolve()) }));
const state = vi.hoisted(() => ({ page: { url: new URL('http://localhost/logs') } }));

vi.mock('$app/navigation', () => ({ goto: navigation.goto }));
vi.mock('$app/state', () => ({ page: state.page }));

describe('SearchField', () => {
	it('reports every change of its text, and Enter to load at once', async () => {
		const onchange = vi.fn();

		render(SearchField, { value: '', label: 'Search', onchange });
		await userEvent.type(screen.getByRole('searchbox'), 'ab{Enter}');

		expect(onchange.mock.calls).toEqual([
			['a', false],
			['ab', false],
			['ab', true]
		]);
	});
});

describe('SearchField clear', () => {
	it('shows a × only with text, which clears it at once', async () => {
		const onchange = vi.fn();
		const { rerender } = render(SearchField, { value: '', label: 'Search', onchange });

		expect(screen.queryByRole('button', { name: 'Clear Search' })).toBeNull();

		await rerender({ value: 'timeout', label: 'Search', onchange });
		await userEvent.click(screen.getByRole('button', { name: 'Clear Search' }));

		expect(onchange).toHaveBeenLastCalledWith('', true);
		expect(document.activeElement).toBe(screen.getByRole('searchbox'));
	});
});

describe('SearchField param', () => {
	it('writes its text into the list address under its name, at once on Enter', async () => {
		state.page.url = new URL('http://localhost/logs?level=error&page=3');
		render(SearchField, { param: 'trace_id', value: '', label: 'Trace ID' });
		await userEvent.type(screen.getByRole('searchbox'), 'abc{Enter}');

		expect(navigation.goto).toHaveBeenLastCalledWith('/logs?level=error&trace_id=abc', {
			reset: false,
			replace: true
		});
	});
});
