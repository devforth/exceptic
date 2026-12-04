<!--
@component
The Projects or Levels filter of a list: a Picker whose options are drawn as project or level
badges; the projects with a field that narrows them by name (there can be many). Without
`onchange` the choice goes into the list's address, its parameter named by `kind`.
-->
<script lang="ts">
	import { page } from '$app/state';
	import { showChanged, shown } from '#lib/navigate.svelte.ts';
	import Badge from './Badge.svelte';
	import LevelBadge from './LevelBadge.svelte';
	import Picker from './Picker.svelte';

	type Props = {
		kind: 'project' | 'level';
		options: readonly string[];
		selected: readonly string[];
		/** Replaces the change of the list's address. */
		onchange?: (selected: string[]) => void;
	};

	let { kind, options, selected, onchange }: Props = $props();

	const chosen = $derived(onchange ? selected : shown(kind, selected));
	const report = (value: string[]) =>
		onchange ? onchange(value) : showChanged(page.url, { [kind]: value });

	const names = {
		project: { label: 'Projects', all: 'All projects' },
		level: { label: 'Levels', all: 'All levels' }
	};
</script>

<Picker
	label={names[kind].label}
	all={names[kind].all}
	{options}
	selected={chosen}
	onchange={report}
	searchText={kind === 'project' ? (name: string) => name : undefined}
>
	{#snippet option(value: string)}
		{#if kind === 'project'}<Badge tone="project" label={value} />{:else}<LevelBadge
				level={value}
			/>{/if}
	{/snippet}
</Picker>
