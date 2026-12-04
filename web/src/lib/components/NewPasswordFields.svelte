<!--
@component
A new password and its repetition, with the server's limits; the errors are the form's fields
password and confirm_password.
-->
<script lang="ts">
	import { limits } from '#lib/api/catalog.gen.ts';
	import TextField from './TextField.svelte';

	type Props = {
		password: string;
		confirmation: string;
		fields: Record<string, string | undefined>;
		label?: string;
		repeatLabel?: string;
	};

	let {
		password = $bindable(),
		confirmation = $bindable(),
		fields,
		label = 'Password',
		repeatLabel = 'Repeat the password'
	}: Props = $props();
</script>

<TextField
	{label}
	name="password"
	type="password"
	bind:value={password}
	note="at least {limits.minPassword} characters"
	minlength={limits.minPassword}
	maxlength={limits.maxPassword}
	autocomplete="new-password"
	required
	error={fields.password}
/>
<TextField
	label={repeatLabel}
	name="confirm_password"
	type="password"
	bind:value={confirmation}
	minlength={limits.minPassword}
	maxlength={limits.maxPassword}
	autocomplete="new-password"
	required
	error={fields.confirm_password}
/>
