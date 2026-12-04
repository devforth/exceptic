import { afterEach, describe, expect, it, vi } from 'vitest';
import { escapeCloses, popupPlace } from './popup.ts';

const box = (left: number, top: number, width: number, height: number) =>
	({ left, top, width, height, right: left + width, bottom: top + height }) as DOMRect;

afterEach(() => {
	vi.restoreAllMocks();
});

describe('popupPlace', () => {
	it('puts a popup wider than its control inside the viewport', () => {
		vi.spyOn(document.documentElement, 'clientWidth', 'get').mockReturnValue(375);

		const place = popupPlace(box(140, 100, 220, 36), { width: 268, height: 300 });

		expect(place).toEqual({ top: 140, left: 375 - 268 - 8, minWidth: 220 });
	});

	it('keeps it under the control where it fits', () => {
		vi.spyOn(document.documentElement, 'clientWidth', 'get').mockReturnValue(1200);

		expect(popupPlace(box(16, 100, 220, 36), { width: 268, height: 300 }).left).toBe(16);
	});
});

describe('popupPlace on the right', () => {
	it('lines a menu up with the right edge of its button, inside the viewport', () => {
		vi.spyOn(document.documentElement, 'clientWidth', 'get').mockReturnValue(1200);

		expect(popupPlace(box(800, 100, 32, 32), { width: 200, height: 100 }, 'right').left).toBe(
			832 - 200
		);
		expect(popupPlace(box(1180, 100, 20, 32), { width: 200, height: 100 }, 'right').left).toBe(
			1200 - 200 - 8
		);
		expect(popupPlace(box(0, 100, 32, 32), { width: 200, height: 100 }, 'right').left).toBe(8);
	});
});

describe('escapeCloses', () => {
	it('closes an open popup on Esc, back on its control, and handles the key', () => {
		const close = vi.fn();
		const escape = new KeyboardEvent('keydown', { key: 'Escape', cancelable: true });

		expect(escapeCloses(escape, true, close)).toBe(true);
		expect(close).toHaveBeenCalledWith(true);
		expect(escape.defaultPrevented).toBe(true);
	});

	it('leaves Esc alone while closed, and other keys', () => {
		const close = vi.fn();
		const escape = new KeyboardEvent('keydown', { key: 'Escape', cancelable: true });

		expect(escapeCloses(escape, false, close)).toBe(false);
		expect(escapeCloses(new KeyboardEvent('keydown', { key: 'a' }), true, close)).toBe(false);
		expect(close).not.toHaveBeenCalled();
		expect(escape.defaultPrevented).toBe(false);
	});
});
