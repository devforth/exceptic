<!--
@component
A page's data from a deferred load (`#lib/deferred.ts`): Loading until it comes, then the
page. While the page loads again (a filter, another record), what it showed stays under
the LoadingBar. A refused
request shows as the error page would (404, 403 with the reason, or the message), a redirect
is followed.
-->
<script lang="ts" generics="Data">
	import { isHttpError, isRedirect } from '@sveltejs/kit';
	import type { Snippet } from 'svelte';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { Pending } from '#lib/pending.svelte.ts';
	import Loading from './Loading.svelte';
	import LoadingBar from './LoadingBar.svelte';
	import Notice from './Notice.svelte';
	import PageTitle from './PageTitle.svelte';
	import StatusPage from './StatusPage.svelte';

	type Props = { value: Promise<Data>; children?: Snippet<[Data]> };

	let { value, children }: Props = $props();

	const loaded = new Pending(() => value);

	const refusal = $derived.by(() => {
		const failure = loaded.failure;

		if (failure === undefined || isRedirect(failure)) return undefined;
		if (isHttpError(failure)) return { status: failure.status, message: failure.body.message };
		if (failure instanceof ApiError) return { status: failure.status, message: failure.message };

		return { status: 500, message: 'Something went wrong.' };
	});

	$effect(() => {
		const failure = loaded.failure;

		// eslint-disable-next-line svelte/no-navigation-without-resolve -- a redirect() the load threw, with an address it resolved
		if (isRedirect(failure)) void goto(failure.location, { replaceState: true });
	});
</script>

{#if refusal}
	{#if refusal.status === 404 || refusal.status === 403}
		<StatusPage status={refusal.status} detail={refusal.message} />
	{:else}
		<PageTitle title="Error" />
		<Notice tone="error">{refusal.message}</Notice>
	{/if}
{:else if loaded.value !== undefined}
	{#if loaded.loading}
		<!-- Read again: the bar over what is shown until the new data comes. -->
		<div class="sticky top-0 z-20 -mb-0.5" role="status" aria-label="Loading"><LoadingBar /></div>
	{/if}
	{@render children?.(loaded.value)}
{:else}
	<Loading />
{/if}
