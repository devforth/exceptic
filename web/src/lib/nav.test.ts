import { describe, expect, it, vi } from 'vitest';
import { issueEventHref, issuesWith, logsWith, section, withQuery } from './nav.ts';

vi.mock('$app/paths', () => ({
	resolve: (route: string, params?: { id?: string }) =>
		route.replace('/(app)', '').replace('[id]', params?.id ?? '')
}));

describe('the app addresses', () => {
	it('encodes a query', () => {
		expect(withQuery('/logs', { query: 'a&b' })).toBe('/logs?query=a%26b');
	});

	it('names the first crumb of a section as the menu does', () => {
		expect(section('users')).toEqual({ label: 'Users', href: '/users' });
		expect(section('mcp')).toEqual({ label: 'MCP', href: '/agents' });
		expect(() => section('nowhere')).toThrow();
	});

	it('links the lists and an event of an issue', () => {
		expect(issuesWith({ project: 'backend' })).toBe('/issues?project=backend');
		expect(logsWith({ trace_id: 'abc' })).toBe('/logs?trace_id=abc');
		expect(issueEventHref('k3x9q2mf', '42')).toBe('/issues/k3x9q2mf?event=42');
	});
});
