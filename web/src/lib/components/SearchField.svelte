<!--
@component
A search field that reports every change of its text (the list waits for changes to stop, see
#lib/navigate.svelte.ts), and on Enter with `now` to load at once; with text a × clears it at
once. With `param` the text goes into the list's address under that name instead. In a FilterBar
it takes the width the other filters leave (at least 200px).
-->
<script lang="ts">
	import { page } from '$app/state';
	import { showChanged, shown } from '#lib/navigate.svelte.ts';
	import ClearButton from './ClearButton.svelte';
	import { controlClasses } from './field.ts';

	type Props = { value: string; label: string } & (
		| { param: string; onchange?: never }
		| { param?: never; onchange: (value: string, now: boolean) => void }
	);

	let { value, label, param, onchange }: Props = $props();

	const text = $derived(param === undefined ? value : shown(param, value));

	function report(changed: string, now: boolean) {
		if (param === undefined) onchange?.(changed, now);
		else showChanged(page.url, { [param]: changed }, { typing: true, now });
	}

	let input: HTMLInputElement | undefined = $state();
</script>

<span class="relative flex min-w-[200px] flex-1">
	<input
		bind:this={input}
		type="search"
		class={[controlClasses, 'w-full pr-8 [&::-webkit-search-cancel-button]:appearance-none']}
		value={text}
		placeholder={label}
		aria-label={label}
		oninput={(event) => report(event.currentTarget.value, false)}
		onkeydown={(event) => {
			if (event.key === 'Enter') report(event.currentTarget.value, true);
		}}
	/>
	{#if text}
		<ClearButton
			label="Clear {label}"
			onclick={() => {
				report('', true);
				input?.focus();
			}}
		/>
	{/if}
</span>
