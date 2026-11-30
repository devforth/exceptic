import { error, redirect } from '@sveltejs/kit';
import { render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { ApiError } from '#lib/api/client.ts';
import LoadedHarness from '../../test/LoadedHarness.svelte';

const navigation = vi.hoisted(() => ({ goto: vi.fn() }));

vi.mock('$app/navigation', () => navigation);
vi.mock('$app/paths', () => ({ resolve: (path: string) => path }));
vi.mock('$app/state', () => ({
	navigating: { to: null },
	page: { route: { id: '/(app)/issues' } }
}));

/** A promise the test settles. */
function later<T>() {
	let settle!: { resolve: (value: T) => void; reject: (failure: unknown) => void };
	const promise = new Promise<T>((resolve, reject) => (settle = { resolve, reject }));

	return { promise, ...settle };
}

describe('Loaded', () => {
	it('shows the loading until the data comes, then the page', async () => {
		const data = later<string>();

		render(LoadedHarness, { value: data.promise });

		expect(screen.getByRole('status', { name: 'Loading' })).toBeTruthy();

		data.resolve('the issues');

		expect(await screen.findByText('the issues')).toBeTruthy();
		expect(screen.queryByRole('status')).toBeNull();
	});

	it('keeps what it showed while the next data loads', async () => {
		const view = render(LoadedHarness, { value: Promise.resolve('page 1') });

		await screen.findByText('page 1');

		const next = later<string>();

		await view.rerender({ value: next.promise });

		expect(screen.getByText('page 1')).toBeTruthy();

		next.resolve('page 2');

		expect(await screen.findByText('page 2')).toBeTruthy();
	});

	it('shows the bar over the page while its data is read again', async () => {
		const view = render(LoadedHarness, { value: Promise.resolve('page 1') });

		await screen.findByText('page 1');
		expect(screen.queryByRole('status', { name: 'Loading' })).toBeNull();

		const next = later<string>();

		await view.rerender({ value: next.promise });

		expect(screen.getByRole('status', { name: 'Loading' })).toBeTruthy();
		expect(screen.getByText('page 1')).toBeTruthy();

		next.resolve('page 2');

		await screen.findByText('page 2');
		expect(screen.queryByRole('status', { name: 'Loading' })).toBeNull();
	});

	it('shows a refusal as the error page would', async () => {
		render(LoadedHarness, { value: Promise.reject(new ApiError(403, 'not in your projects')) });

		expect(await screen.findByText('You do not have access to this')).toBeTruthy();
		expect(screen.getByText('not in your projects')).toBeTruthy();
	});

	it('shows a page error thrown in the load', async () => {
		const failure = (() => {
			try {
				error(404, 'no such project');
			} catch (thrown) {
				return thrown;
			}
		})();

		render(LoadedHarness, { value: Promise.reject(failure as Error) });

		expect(await screen.findByText('Page not found')).toBeTruthy();
	});

	it('follows a redirect thrown in the load', async () => {
		const thrown = (() => {
			try {
				redirect(307, '/account');
			} catch (caught) {
				return caught;
			}
		})();

		render(LoadedHarness, { value: Promise.reject(thrown as Error) });

		await vi.waitFor(() =>
			expect(navigation.goto).toHaveBeenCalledWith('/account', { replaceState: true })
		);
	});
});
