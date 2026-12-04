<!--
@component
A short label: a level or role filled in its tone, or a project outlined in its color (from
the session, or `color` for one not saved yet; set through the style: directive, which the CSP
allows), with `size="heading"` beside a page's title. A project the session does not know (a
deleted one's "name (deleted)" or "#N") is muted and never a link. With an href it is a link; with `onclick`
a button (`expanded`: what it opens is open, a popup); with `remove` the whole badge
links to where it goes away (a filter's value), a × inside it. A state (on, off) is a StatusText.
-->
<script lang="ts">
	import { session } from '#lib/session.svelte.ts';
	import type { BadgeTone } from './badge.ts';

	type Props = {
		tone: BadgeTone;
		/** The text; for a project, its name. */
		label: string;
		href?: string;
		title?: string;
		/** project: this color instead of the saved one (a preview), #rrggbb. */
		color?: string;
		/** heading: a project beside a page's title (Connect backend). */
		size?: 'default' | 'heading';
		/** A × inside the badge: the address without it and the ×'s accessible name. */
		remove?: { href: string; label: string };
		/** A button that opens a popup (ProjectsSummary's "+2 more"). */
		onclick?: () => void;
		expanded?: boolean;
	};

	let {
		tone,
		label,
		href,
		title,
		color: chosen,
		size = 'default',
		remove,
		onclick,
		expanded
	}: Props = $props();

	const filled = 'px-[7px] py-px align-[2px] lowercase';

	const tones: Record<BadgeTone, string> = {
		error: `${filled} bg-error-badge text-error`,
		warning: `${filled} bg-warning-bg text-warning`,
		success: `${filled} bg-success-bg text-success`,
		info: `${filled} bg-info-bg text-info`,
		debug: `${filled} bg-debug-bg text-debug`,
		plain: `${filled} bg-code-bg text-text`,
		// Outlined in grey, for what must show on any row: ProjectsSummary's "+2 more".
		outline: 'border border-border px-[7px] align-[1px] text-muted',
		project:
			'border border-project-text px-[7px] align-[1px] text-project-text first-letter:uppercase'
	};

	const project = $derived(tone === 'project' ? label : undefined);
	const known = $derived(session.value?.project_colors);
	// Not a current project (a preview's chosen color is one about to be saved).
	const gone = $derived(Boolean(project && !chosen && known && !(project in known)));
	const color = $derived(project && !gone ? (chosen ?? known?.[project]) : undefined);
	const link = $derived(gone ? undefined : href);

	const classes = $derived([
		'inline-block rounded-full font-semibold whitespace-nowrap forced-colors:border',
		size === 'heading' ? 'text-h2' : 'text-2xs',
		gone ? `${tones.outline} first-letter:uppercase` : tones[tone],
		(link || remove || onclick) && 'no-underline hover:no-underline hover:brightness-92',
		onclick && 'cursor-pointer border-0 focus-ring',
		remove && 'group inline-flex items-center gap-0.5 pr-[3px] focus-ring'
	]);
</script>

<!-- A link with href or remove (callers pass resolved paths), else plain text; a removable badge
     is a link as a whole, its × a sign of what it does. -->
<svelte:element
	this={onclick ? 'button' : link || remove ? 'a' : 'span'}
	href={onclick ? undefined : (remove?.href ?? link)}
	type={onclick ? 'button' : undefined}
	role={onclick ? 'button' : undefined}
	{onclick}
	aria-expanded={onclick ? expanded : undefined}
	aria-haspopup={onclick ? 'dialog' : undefined}
	class={classes}
	title={remove ? 'Remove' : title}
	aria-label={remove?.label}
	data-project={project}
	style:--project-color={color}
>
	<!-- A flex badge (remove) has no first letter of its own: its label carries the project's capital. -->
	{#if remove}<span class={[tone === 'project' && 'inline-block first-letter:uppercase']}>
			{label}
		</span>{:else}{label}{/if}
	{#if remove}
		<span
			class="inline-flex size-3.5 items-center justify-center rounded-full text-xs leading-none opacity-70 group-hover:bg-text/10 group-hover:opacity-100"
			aria-hidden="true"
		>
			×
		</span>
	{/if}
</svelte:element>
