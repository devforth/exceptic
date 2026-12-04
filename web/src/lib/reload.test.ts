import { afterEach, describe, expect, it, vi } from 'vitest';
import { reloadAfter } from './reload.ts';
import { toast } from './toast.svelte.ts';

const navigation = vi.hoisted(() => ({ invalidateAll: vi.fn(() => Promise.resolve()) }));

vi.mock('$app/navigation', () => navigation);

afterEach(() => navigation.invalidateAll.mockClear());

describe('reloadAfter', () => {
	it('says what was done and reloads the page', () => {
		const show = vi.spyOn(toast, 'show');

		reloadAfter('Saved.');

		expect(show).toHaveBeenCalledWith('Saved.');
		expect(navigation.invalidateAll).toHaveBeenCalledOnce();
		show.mockRestore();
	});

	it('reloads without a message', () => {
		const show = vi.spyOn(toast, 'show');

		reloadAfter();

		expect(show).not.toHaveBeenCalled();
		expect(navigation.invalidateAll).toHaveBeenCalledOnce();
		show.mockRestore();
	});

	it('does not fail the change when the reload fails', () => {
		navigation.invalidateAll.mockReturnValueOnce(Promise.reject(new Error('offline')));

		expect(() => reloadAfter()).not.toThrow();
	});
});
