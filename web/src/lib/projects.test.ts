import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Out } from '#lib/api/client.ts';
import { projectPalette } from '#lib/api/catalog.gen.ts';
import {
	deleteConfirmation,
	deleteProject,
	droppedAcross,
	droppedLine,
	droppedSince,
	droppedSummary,
	droppedTotals,
	freeColor,
	keptFacts,
	errorsKept,
	paletteName,
	pauseToggle,
	projectFormValues,
	projectInput,
	projectState,
	setProjectActive,
	bySize,
	usageSegments
} from './projects.ts';

const fetchMock = vi.fn<typeof fetch>();

beforeEach(() => vi.stubGlobal('fetch', fetchMock));

afterEach(() => {
	vi.unstubAllGlobals();
	fetchMock.mockReset();
});

describe('deleting a project', () => {
	it('names the project and what goes with it', () => {
		expect(deleteConfirmation('mobile')).toEqual({
			title: 'Delete project',
			message:
				'Delete the project mobile? Its DSN stops working at once. Its issues, events and logs are kept 30 days, when an admin can restore it, then deleted (sooner if the database fills up).',
			confirmLabel: 'Delete'
		});
	});

	it('sends its ID', async () => {
		fetchMock.mockResolvedValue(new Response('{"done":"deleted project mobile"}', { status: 200 }));

		await deleteProject(12345678);

		const [url, init] = fetchMock.mock.calls[0];

		expect(url).toBe('/api/ui/delete_project');
		expect(JSON.parse(init?.body as string)).toEqual({ project: '12345678' });
	});
});

describe('pausing a project', () => {
	it('sends the new state', async () => {
		fetchMock.mockResolvedValue(new Response('{}', { status: 200 }));

		await setProjectActive({ id: 12345678, name: 'mobile' }, false);

		const [url, init] = fetchMock.mock.calls[0];

		expect(url).toBe('/api/ui/set_project_active');
		expect(JSON.parse(init?.body as string)).toEqual({ project: '12345678', active: false });
	});

	it('shows the state and the action that switches it', () => {
		expect(projectState(true)).toEqual({ label: 'Paused', tone: 'muted' });
		expect(projectState(false)).toEqual({ label: 'Active', tone: 'success' });
		expect(pauseToggle(true)).toEqual({ label: 'Resume recording', icon: 'resume' });
		expect(pauseToggle(false)).toEqual({ label: 'Pause recording', icon: 'pause' });
	});
});

describe('projectFormValues', () => {
	it('fills the form from a stored project', () => {
		expect(
			projectFormValues({
				shown_color: '#123456',
				log_levels: null,
				disk_share: 40,
				allowed_origins: ['https://app.example.com', 'https://*.example.com']
			})
		).toEqual({
			color: '#123456',
			logLevels: [],
			diskShare: 40,
			allowedOrigins: 'https://app.example.com, https://*.example.com'
		});
	});
});

describe('projectInput', () => {
	it('sends the whole form, empty level lists included', () => {
		expect(
			projectInput({
				color: '#123456',
				logLevels: [],
				diskShare: 40,
				allowedOrigins: ' https://app.example.com,https://*.example.com\n'
			})
		).toEqual({
			color: '#123456',
			log_levels: [],
			disk_share: 40,
			allowed_origins: ['https://app.example.com', 'https://*.example.com']
		});
	});
});

describe('freeColor', () => {
	it('takes the first palette color no project shows', () => {
		expect(freeColor([projectPalette[0].color.toUpperCase()], '#000000')).toBe(
			projectPalette[1].color
		);
	});

	it('falls back when every one is taken', () => {
		expect(
			freeColor(
				projectPalette.map((entry) => entry.color),
				'#123456'
			)
		).toBe('#123456');
	});
});

describe('keptFacts', () => {
	// Local times: days are calendar days of the viewer's time zone.
	const now = new Date(2026, 10, 23, 0, 10).getTime();

	it('counts calendar days back to the oldest record of each kind', () => {
		expect(
			keptFacts(
				{
					logs_below_error: new Date(2026, 10, 20, 23, 50).toISOString(),
					errors: new Date(2026, 10, 22, 0, 5).toISOString()
				},
				now
			)
		).toEqual([
			{ label: 'Logs below error', value: '3 days', detail: 'since 20 Nov' },
			{ label: 'Error logs', value: 'none stored' },
			{ label: 'Errors', value: '1 day', detail: 'since 22 Nov' }
		]);
	});

	it('says today for a record of the same day', () => {
		expect(keptFacts({ errors: new Date(2026, 10, 23, 0, 1).toISOString() }, now)[2]).toEqual({
			label: 'Errors',
			value: 'today',
			detail: 'since 23 Nov'
		});
	});
});

describe('paletteName', () => {
	it('names the generated palette colors only', () => {
		expect(paletteName('#2563EB')).toBe('Blue');
		expect(paletteName('#123456')).toBeUndefined();
	});
});

describe('usageSegments', () => {
	const storage = {
		used_bytes: 400,
		used: '400 B',
		limit_bytes: 1000,
		limit: '1000 B',
		percent: 40,
		files_bytes: 600,
		files: '600 B',
		cleanup_start_percent: 99,
		cleanup_stop_percent: 80,
		projects: [
			{ id: 1, name: 'backend', bytes: 300, size: '300 B', limit_bytes: 0, oldest: {} },
			{ id: 2, name: 'frontend', bytes: 0, size: '0 B', limit_bytes: 0, oldest: {} }
		],
		other_bytes: 100,
		other: '100 B'
	};

	it('splits the limit into the projects with data and the rest', () => {
		expect(usageSegments(storage, (name) => (name === 'backend' ? '#2563eb' : undefined))).toEqual([
			{ label: 'backend: 300 B', percent: 30, color: '#2563eb' },
			{ label: 'Other: 100 B', percent: 10 }
		]);
	});
});

describe('errorsKept', () => {
	const now = new Date(2026, 10, 23, 12).getTime();

	it('says how far back the errors go, not the logs', () => {
		expect(
			errorsKept(
				{
					errors: new Date(2026, 10, 16, 9).toISOString(),
					logs_below_error: new Date(2026, 10, 10, 9).toISOString()
				},
				now
			)
		).toBe('errors kept 7 days');
		expect(errorsKept({ errors: new Date(2026, 10, 22, 9).toISOString() }, now)).toBe(
			'errors kept 1 day'
		);
		expect(errorsKept({ errors: new Date(2026, 10, 23, 1).toISOString() }, now)).toBe(
			'errors kept today'
		);
	});

	it('says nothing without errors', () => {
		expect(errorsKept({ error_logs: new Date(2026, 10, 20).toISOString() }, now)).toBeUndefined();
		expect(errorsKept(undefined, now)).toBeUndefined();
	});
});

describe('what a project dropped', () => {
	it('sums each kind over its reasons', () => {
		expect(
			droppedSummary([
				{ kind: 'logs', count: 50000, reason: 'rate_limit', reason_text: 'rate limit' },
				{
					kind: 'logs',
					count: 22100,
					reason: 'sdk_rate_limit',
					reason_text: 'held back by the SDK during a rate limit'
				},
				{ kind: 'envelopes', count: 1, reason: 'too_large', reason_text: 'too large' }
			])
		).toBe('Dropped in 24 h: 72,100 logs, 1 envelope');
	});

	it('says nothing when nothing was dropped', () => {
		expect(droppedSummary([])).toBeUndefined();
		expect(droppedSummary(null)).toBeUndefined();
	});
});

describe('what a project dropped since its first drop', () => {
	const since = new Date(2026, 10, 25, 12).toISOString();

	it('names the kinds dropped', () => {
		expect(droppedSince({ logs: 220400, events: 2404, since, last: since })).toBe(
			'Dropped since 25 Nov: 220,400 logs, 2,404 events'
		);
		expect(droppedSince({ logs: 0, events: 1, since, last: since })).toBe(
			'Dropped since 25 Nov: 1 event'
		);
	});

	it('says nothing when nothing was dropped', () => {
		expect(droppedSince({ logs: 0, events: 0, since, last: since })).toBeUndefined();
		expect(droppedSince(undefined)).toBeUndefined();
	});
});

describe('the dropped line of a project', () => {
	const since = new Date(2026, 10, 25, 12).toISOString();
	const envelopes = [
		{ kind: 'envelopes', count: 3, reason: 'too_large', reason_text: 'too large' }
	];

	it('prefers the total since the first drop', () => {
		expect(droppedLine({ logs: 0, events: 2, since, last: since }, envelopes)).toBe(
			'Dropped since 25 Nov: 2 events'
		);
	});

	it('falls back to the last day when only whole requests were refused', () => {
		expect(droppedLine(undefined, envelopes)).toBe('Dropped in 24 h: 3 envelopes');
		expect(droppedLine(undefined, [])).toBeUndefined();
	});
});

describe('droppedAcross', () => {
	it('adds the projects up since the earliest first drop', () => {
		const early = new Date(2026, 10, 20, 12).toISOString();
		const late = new Date(2026, 10, 25, 12).toISOString();

		expect(
			droppedAcross([
				{ dropped: { logs: 100, events: 0, since: late, last: late } },
				{},
				{ dropped: { logs: 0, events: 3, since: early, last: early } }
			])
		).toEqual({ logs: 100, events: 3, since: early, last: late });
		expect(droppedAcross([{}])).toBeUndefined();
	});
});

describe('bySize', () => {
	it('puts the largest project first, those without data last', () => {
		const storage = {
			projects: [
				{ id: 1, bytes: 10 },
				{ id: 2, bytes: 300 },
				{ id: 3, bytes: 0 }
			]
		} as Out<'get_storage'>;

		expect(
			bySize([{ id: 1 }, { id: 2 }, { id: 3 }, { id: 4 }], storage).map((project) => project.id)
		).toEqual([2, 1, 3, 4]);
	});
});

describe('droppedTotals', () => {
	it('adds up every project by kind and reason, largest first', () => {
		const storage = {
			projects: [
				{ dropped: [{ kind: 'logs', count: 5, reason: 'full', reason_text: 'database full' }] },
				{
					dropped: [
						{ kind: 'logs', count: 7, reason: 'full', reason_text: 'database full' },
						{ kind: 'events', count: 20, reason: 'rate_limit', reason_text: 'rate limit' }
					]
				},
				{ dropped: null }
			]
		} as unknown as Parameters<typeof droppedTotals>[0];

		expect(droppedTotals(storage)).toEqual([
			{ kind: 'events', count: 20, reason: 'rate_limit', reason_text: 'rate limit' },
			{ kind: 'logs', count: 12, reason: 'full', reason_text: 'database full' }
		]);
	});
});
