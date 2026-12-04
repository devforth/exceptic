<!--
@component
A page's data from a deferred load (`#lib/deferred.ts`): Loading until it comes, then the
page. While the page loads again (a filter, another record), what it showed stays until
the new data comes. A refused
request shows as the error page would (404, 403 with the reason, or the message), a redirect
is followed.
-->
<script lang="ts" generics="Data">
	import { isRedirect } from '@sveltejs/kit';
	import type { Snippet } from 'svelte';
	import { goto } from '$app/navigation';
	import { refusalOf } from '#lib/api/client.ts';
	import { Pending } from '#lib/pending.svelte.ts';
	import ErrorPage from './ErrorPage.svelte';
	import Loading from './Loading.svelte';

	type Props = { value: Promise<Data>; children?: Snippet<[Data]> };

	let { value, children }: Props = $props();

	const loaded = new Pending(() => value);

	const refusal = $derived(
		loaded.failure === undefined || isRedirect(loaded.failure)
			? undefined
			: refusalOf(loaded.failure)
	);

	$effect(() => {
		const failure = loaded.failure;

		// eslint-disable-next-line svelte/no-navigation-without-resolve -- a redirect() the load threw, with an address it resolved
		if (isRedirect(failure)) void goto(failure.location, { replaceState: true });
	});
</script>

{#if refusal}
	<ErrorPage {...refusal} />
{:else if loaded.value !== undefined}
	{@render children?.(loaded.value)}
{:else}
	<Loading />
{/if}
