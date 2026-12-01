import { describe, expect, it } from 'vitest';
import { lockedOut, type Session } from '#lib/session.svelte.ts';

const viewer = (temporary: boolean) =>
	({ user: { id: 'k3x9q2mf', must_change_password: temporary } }) as Session;

describe('the app layout', () => {
	it('sends a temporary password to the account page, and only there', () => {
		expect(lockedOut(viewer(true), '/(app)/logs')).toBe(true);
		expect(lockedOut(viewer(true), '/(app)/account')).toBe(false);
	});

	it('opens every page with the user’s own password', () => {
		expect(lockedOut(viewer(false), '/(app)/logs')).toBe(false);
	});

	it('locks nothing before the session is known', () => {
		expect(lockedOut(undefined, '/(app)/logs')).toBe(false);
	});
});
