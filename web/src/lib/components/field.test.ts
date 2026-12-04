import { describe, expect, it } from 'vitest';
import { describedBy } from './field.ts';

describe('describedBy', () => {
	it('joins the ids that are set', () => {
		expect(describedBy('a-description', false, undefined, 'a-error')).toBe('a-description a-error');
	});

	it('is undefined when nothing describes the field', () => {
		expect(describedBy(false, undefined, '')).toBeUndefined();
	});
});
