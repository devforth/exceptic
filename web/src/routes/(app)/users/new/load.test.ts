import { describe, expect, it, vi } from 'vitest';
import type { PageLoadEvent } from './$types';
import { load } from './+page.ts';

describe('the new user page', () => {
	it('offers the viewer their projects, whatever the role, read through the load fetch', async () => {
		const fetch = vi.fn(() => Promise.resolve(Response.json({ items: [] })));
		const global = vi.spyOn(window, 'fetch');
		const event = { fetch } as unknown as PageLoadEvent;

		await expect(load(event).loaded).resolves.toEqual({ projects: [] });
		expect(fetch).toHaveBeenCalledOnce();
		expect(global).not.toHaveBeenCalled();
	});
});
