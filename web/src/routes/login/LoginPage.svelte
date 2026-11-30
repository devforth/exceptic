<!--
The login, outside the app's shell: no menu and no session request. The server decides where
to go after it (a local path only); a full load opens that page with a fresh session.
-->
<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { send } from '#lib/api/client.ts';
	import Card from '#lib/components/Card.svelte';
	import { titleClasses } from '#lib/components/heading.ts';
	import { formClasses } from '#lib/components/field.ts';
	import FormActions from '#lib/components/FormActions.svelte';
	import GoogleSignInButton from '#lib/components/GoogleSignInButton.svelte';
	import Notice from '#lib/components/Notice.svelte';
	import PageTitle from '#lib/components/PageTitle.svelte';
	import TextField from '#lib/components/TextField.svelte';
	import { FormState } from '#lib/form.svelte.ts';
	import type { PageData } from './$types';
	import { googleRefusal } from './login.ts';
	import SetupAdminForm from './SetupAdminForm.svelte';

	let { data }: { data: Awaited<PageData['loaded']> } = $props();

	const form = new FormState();
	const refusal = $derived(googleRefusal(page.url));
	let email = $state('');
	let password = $state('');
	/** The login was ADMIN_EMAIL and ADMIN_PASSWORD while there is no admin. */
	let setup = $state(false);
	let element: HTMLFormElement | undefined = $state();

	function focus(name: string) {
		element?.querySelector<HTMLInputElement>(`input[name="${name}"]`)?.focus();
	}

	onMount(() => focus('email'));

	async function submit(event: SubmitEvent) {
		event.preventDefault();

		let next = '';
		let setupNext = false;
		const loggedIn = await form.submit(async () => {
			({ next, setup: setupNext = false } = await send('login', {
				email,
				password,
				next: page.url.searchParams.get('next') ?? ''
			}));
		});

		if (loggedIn && setupNext) {
			setup = true;

			return;
		}

		if (loggedIn) {
			location.assign(next);

			return;
		}

		password = '';
		focus('password');
	}
</script>

<PageTitle title="Log in" />

<main class="mx-auto flex min-h-dvh w-full max-w-[340px] flex-col justify-center px-4 py-16">
	<Card>
		<h1 class={titleClasses}>{data.state.app_name}</h1>
		{#if data.state.disabled}
			<Notice tone="info">{data.state.disabled}</Notice>
		{:else if setup}
			<SetupAdminForm />
		{:else}
			<form bind:this={element} onsubmit={submit} class={formClasses}>
				<TextField label="Email" name="email" bind:value={email} autocomplete="username" required />
				<TextField
					label="Password"
					name="password"
					type="password"
					bind:value={password}
					autocomplete="current-password"
					required
				/>
				<FormActions {form} stretch>Log in</FormActions>
			</form>
			{#if data.state.google}
				<div class="mt-4 flex flex-col gap-3">
					<p class="text-center text-xs text-muted">or</p>
					{#if refusal}<Notice tone="error" alert>{refusal}</Notice>{/if}
					<GoogleSignInButton next={page.url.searchParams.get('next') ?? ''} />
				</div>
			{/if}
		{/if}
	</Card>
</main>
