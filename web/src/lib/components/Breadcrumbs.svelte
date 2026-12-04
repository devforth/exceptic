<!--
@component
The path above a page's title, "Projects / backend": the parents muted, then current, the page
itself. Esc follows the last parent (one level up), unless a field has the focus or a
dialog, menu or dropdown is open (#lib/escape.ts). It is decided on keydown and followed on
keyup: Firefox stops loading a page on Esc, which would cancel a navigation started on keydown.
-->
<script lang="ts">
	import { page } from '$app/state';
	import { escapeGoesBack } from '#lib/escape.ts';
	import type { Crumb } from '#lib/nav.ts';

	let { parents, current }: { parents: Crumb[]; current: string } = $props();

	let parent: HTMLAnchorElement | undefined = $state();
	let backOnKeyup = false;

	function keydown(event: KeyboardEvent) {
		backOnKeyup = parent !== undefined && escapeGoesBack(event);

		if (backOnKeyup) event.preventDefault();
	}

	// A click, so the app's router follows the link as it follows any other.
	function keyup(event: KeyboardEvent) {
		if (event.key === 'Escape' && backOnKeyup) parent?.click();

		backOnKeyup = false;
	}

	const linkClasses = 'rounded-control text-muted no-underline focus-ring hover:text-text';
</script>

{#snippet separator()}<span class="text-muted opacity-50" aria-hidden="true">/</span>{/snippet}

<svelte:document onkeydown={keydown} onkeyup={keyup} />

<nav aria-label="Breadcrumb" class="mb-1.5">
	<ol class="flex flex-wrap items-center gap-1.5 text-label">
		<!-- eslint-disable svelte/no-navigation-without-resolve -- callers pass resolved paths -->
		{#each parents as item, index (item.href)}
			<li class="flex items-center gap-1.5">
				{#if index > 0}{@render separator()}{/if}
				{#if index === parents.length - 1}
					<a bind:this={parent} href={item.href} title="Back (Esc)" class={linkClasses}>
						{item.label}
					</a>
				{:else}
					<a href={item.href} class={linkClasses}>{item.label}</a>
				{/if}
			</li>
		{/each}
		<li class="flex items-center gap-1.5">
			{#if parents.length}{@render separator()}{/if}
			<a
				href={page.url.pathname}
				aria-current="page"
				class={[linkClasses, 'font-semibold text-text']}
			>
				{current}
			</a>
		</li>
		<!-- eslint-enable svelte/no-navigation-without-resolve -->
	</ol>
</nav>
