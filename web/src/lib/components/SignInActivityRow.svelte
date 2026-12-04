<!--
@component
The Security row that opens a user's sessions and sign-ins (SignInActivity) in a wide dialog: the
viewer's own without user.
-->
<script lang="ts">
	import ActionRow from './ActionRow.svelte';
	import Dialog from './Dialog.svelte';
	import SignInActivity from './SignInActivity.svelte';

	type Props = {
		user?: { id: string; display_name: string };
		changeable: boolean;
		reason?: string;
	};

	let { user, changeable, reason }: Props = $props();

	let open = $state(false);
</script>

<ActionRow
	icon="sessions"
	label="Sessions and sign-ins"
	description="Where {user ? 'they are' : 'you are'} signed in, every attempt and Google"
	onclick={() => (open = true)}
/>
<Dialog
	title={user ? `Sessions and sign-ins of ${user.display_name}` : 'Sessions and sign-ins'}
	bind:open
	size="wide"
>
	{#if open}<SignInActivity userId={user?.id} {changeable} {reason} />{/if}
</Dialog>
