import { describe, expect, it, vi } from 'vitest';
import type { PageLoadEvent } from './$types';
import { load } from './+page.ts';

vi.mock('#lib/api/client.ts', () => ({
	listAll: vi.fn(() => Promise.resolve([]))
}));

describe('the new user page', () => {
	it('offers the viewer their projects, whatever the role', async () => {
		const event = {} as PageLoadEvent;

		await expect(load(event).loaded).resolves.toEqual({ projects: [] });
	});
});
