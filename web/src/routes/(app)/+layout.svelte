<script lang="ts">
	import { afterNavigate, goto, invalidate } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import Loaded from '#lib/components/Loaded.svelte';
	import Sidebar from '#lib/components/Sidebar.svelte';
	import { Pending } from '#lib/pending.svelte.ts';
	import { lockedOut, session } from '#lib/session.svelte.ts';
	import type { LayoutProps } from './$types';

	let { data, children }: LayoutProps = $props();

	// The session the pages read (session.current); the last one stays while it is read again.
	const loaded = new Pending(() => data.session);

	session.set(() => loaded.value);

	// A temporary password: only the account page is open, to choose one.
	const locked = $derived(lockedOut(loaded.value, page.route.id));

	$effect(() => {
		if (locked) void goto(resolve('/(app)/account'), { replaceState: true });
	});

	// The unresolved count changes while the user works: recount on every page, not on the
	// first, nor when a page only changes its address (a tab, shallow).
	afterNavigate((navigation) => {
		if (navigation.type !== 'enter' && !navigation.shallow) {
			void invalidate('app:session');
		}
	});
</script>

<div class="flex min-h-screen max-sidebar:flex-col">
	{#if loaded.value && !locked}
		<Sidebar session={loaded.value} />
		<main class="mx-auto w-full max-w-page min-w-0 flex-1 px-4 pt-6 pb-16">
			{@render children()}
		</main>
	{:else}
		<main class="mx-auto w-full max-w-page min-w-0 flex-1 px-4 pt-6 pb-16">
			<!-- Loading, or why the session could not be read. -->
			<Loaded value={data.session} />
		</main>
	{/if}
</div>
