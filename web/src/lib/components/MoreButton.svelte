<!--
@component
"+N more" after the values a row has room for: an outlined badge that opens the rest (children) in
a popup under it, fixed so a table's scroll box does not cut it. Esc, a click outside or a link
inside closes it. ProjectsSummary's `limit` uses it.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import Badge from './Badge.svelte';
	import { Popup } from './popup.svelte.ts';
	import { popupClasses } from './surface.ts';

	type Props = {
		/** How many values the popup holds. */
		count: number;
		/** The popup's accessible name and the button's tooltip, e.g. "19 more projects". */
		label: string;
		children: Snippet;
	};

	let { count, label, children }: Props = $props();

	let box: HTMLElement | undefined = $state();
	let element: HTMLElement | undefined = $state();
	const popup = new Popup(() => ({
		control: box?.querySelector('button'),
		popup: element,
		inside: [box]
	}));

	const toggle = () => (popup.open ? popup.close(false) : popup.show());
	const keydown = (event: KeyboardEvent) => void popup.escape(event);
</script>

<svelte:window onkeydown={keydown} />

<span bind:this={box} class="ml-1 inline-flex">
	<Badge
		tone="outline"
		label="+{count} more"
		title={label}
		expanded={popup.open}
		onclick={toggle}
	/>
	{#if popup.open}
		<span
			bind:this={element}
			data-popup
			role="dialog"
			aria-label={label}
			tabindex="-1"
			class={[popupClasses, 'fixed z-40 flex max-w-80 flex-wrap gap-1 p-2']}
			style:top="{popup.place.top}px"
			style:left="{popup.place.left}px"
			onkeydown={keydown}
			onclick={(event) => {
				if ((event.target as Element).closest('a')) popup.close(false);
			}}
		>
			{@render children()}
		</span>
	{/if}
</span>
