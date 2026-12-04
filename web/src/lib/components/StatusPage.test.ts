import { render, screen } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import StatusPage from './StatusPage.svelte';

vi.mock('$app/paths', () => ({ resolve: (route: string) => route.replace('/(app)', '') }));

describe('StatusPage', () => {
	beforeEach(() => {
		document.title = 'Design system';
	});

	it('names the browser tab after the refusal', () => {
		render(StatusPage, { status: 403 });

		expect(screen.getByRole('heading', { name: 'You do not have access to this' })).toBeTruthy();
		expect(document.title).toBe('You do not have access to this');
	});

	it('leaves the tab title of the page around a sample', () => {
		render(StatusPage, { tabTitle: false });

		expect(screen.getByRole('heading', { name: 'Page not found' })).toBeTruthy();
		expect(document.title).toBe('Design system');
	});
});
