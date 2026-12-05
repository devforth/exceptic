import { render, screen } from '@testing-library/svelte';
import { createRawSnippet } from 'svelte';
import { describe, expect, it, vi } from 'vitest';
import { session, type Session } from '#lib/session.svelte.ts';
import Badge from './Badge.svelte';
import StatusBadge from './StatusBadge.svelte';
import StatusText from './StatusText.svelte';

vi.mock('$app/state', () => ({ page: { data: {} } }));

describe('StatusText', () => {
	it('draws a state as a pill with a dot hidden from screen readers', () => {
		const { container } = render(StatusText, {
			tone: 'success',
			children: createRawSnippet(() => ({ render: () => '<span>Active</span>' }))
		});

		expect(container.textContent?.trim()).toBe('Active');
		expect(container.querySelector('[aria-hidden="true"]')?.textContent).toBe('');
	});
});

describe('Badge', () => {
	it('names a project badge by its project', () => {
		const { container } = render(Badge, { tone: 'project', label: 'backend' });

		expect(container.querySelector('[data-project="backend"]')?.textContent?.trim()).toBe(
			'backend'
		);
	});

	it('links only a project the session knows, never a deleted one', () => {
		session.set(() => ({ project_colors: { backend: '#123456' } }) as unknown as Session);

		const known = render(Badge, { tone: 'project', label: 'backend', href: '/issues' });
		const deleted = render(Badge, { tone: 'project', label: '#7', href: '/issues' });

		expect(known.container.querySelector('a')?.getAttribute('href')).toBe('/issues');
		expect(deleted.container.querySelector('a')).toBeNull();
		session.set(() => undefined);
	});

	it('mutes a deleted project, never as a link, and keeps a preview of a new one in its color', () => {
		session.set(() => ({ project_colors: { backend: '#123456' } }) as unknown as Session);

		const deleted = render(Badge, { tone: 'project', label: 'billing (deleted)', href: '/issues' });
		const preview = render(Badge, { tone: 'project', label: 'mobile', color: '#0d9488' });
		const badge = deleted.container.querySelector('[data-project="billing (deleted)"]');

		expect(badge?.tagName).toBe('SPAN');
		expect(badge?.classList).toContain('text-muted');
		expect(badge?.classList).not.toContain('text-project-text');
		expect(preview.container.querySelector('[data-project="mobile"]')?.classList).toContain(
			'text-project-text'
		);
		session.set(() => undefined);
	});
});

describe('StatusBadge', () => {
	it('is text with its meaning in the tooltip; "all" has no sign', () => {
		render(StatusBadge, { status: 'all' });

		expect(screen.getByText('all').getAttribute('title')).toBeNull();
		expect(screen.getByText('all').querySelector('[aria-hidden="true"]')).toBeNull();
	});
});
