<!--
@component
The form of a new user (email, name, role, projects) and of an existing one. The projects offered are the viewer's; a user's projects the viewer does not have are
not shown and stay as they are. An admin has every project, so the field shows only for the role user. save sends it; a refusal shows at its fields.
-->
<script lang="ts">
	import { help, limits } from '#lib/api/catalog.gen.ts';
	import { formClasses } from '#lib/components/field.ts';
	import FormActions from '#lib/components/FormActions.svelte';
	import ProjectsChoice from '#lib/components/ProjectsChoice.svelte';
	import {
		projectsInput,
		type ProjectRef,
		type ProjectsInput
	} from '#lib/components/projectsChoice.ts';
	import RoleChoices from '#lib/components/RoleChoices.svelte';
	import { isAssignable } from '#lib/components/role.ts';
	import TextField from '#lib/components/TextField.svelte';
	import { FormState } from '#lib/form.svelte.ts';
	import { session } from '#lib/session.svelte.ts';
	import type { UserInput } from './users.ts';

	type Props = {
		/** The projects the viewer may give. */
		projects: ProjectRef[];
		/** The user as stored, their projects as the viewer is shown them; none for a new one. */
		user?: {
			email: string;
			name: string;
			role: string;
			allProjects: boolean;
			projectIds: number[];
			accessEditable: boolean;
			accessReason?: string;
			/** Why the viewer may not change the email, name and role (they lack some of the user's projects). */
			takeOverLocked?: string;
		};
		submitLabel: string;
		save: (input: UserInput) => Promise<unknown>;
	};

	let { projects, user, submitLabel, save }: Props = $props();

	// The viewer may give All projects when they have every one, and the roles get_session names.
	const viewerAll = $derived(session.current.all_projects);
	const roles = $derived(session.current.assignable_roles ?? []);

	let email = $derived(user?.email ?? '');
	let name = $derived(user?.name ?? '');
	// A new user is a user unless chosen otherwise.
	let role = $derived(user && isAssignable(user.role) ? user.role : 'user');
	// A new user gets what the viewer has: All, or the viewer's projects.
	let allProjects = $derived(user ? user.allProjects : viewerAll);
	let projectIds: string[] = $derived(
		user ? user.projectIds.map(String) : viewerAll ? [] : projects.map((p) => String(p.id))
	);
	const editable = $derived(user?.accessEditable ?? true);
	// An admin has every project: nothing to choose or send.
	const limited = $derived(role !== 'admin');
	const access = (): ProjectsInput | undefined =>
		editable && limited ? projectsInput(projects, allProjects, projectIds) : undefined;

	// A saved user is sent only once changed.
	// svelte-ignore state_referenced_locally
	const form = new FormState(
		user ? () => ({ name: name.trim(), role, access: access() }) : undefined
	);

	function submit(event: SubmitEvent) {
		event.preventDefault();

		const chosen = access();

		void form.submit(() => save({ email, name, role, ...(chosen ? { access: chosen } : {}) }));
	}
</script>

<form onsubmit={submit} class={formClasses}>
	{#if user}
		<!-- The email is set once, when the user is added: to use another, add a new user. -->
		<TextField label="Email" name="email" value={email} readonly />
	{:else}
		<TextField
			label="Email"
			name="email"
			type="email"
			bind:value={email}
			maxlength={limits.email}
			autocomplete="off"
			required
			error={form.fields.email}
		/>
	{/if}
	{#if user?.takeOverLocked}
		<TextField label="Name" name="name" value={name} readonly description={user.takeOverLocked} />
	{:else}
		<TextField
			label="Name"
			name="name"
			bind:value={name}
			note="optional: the email before @ when empty"
			maxlength={limits.displayName}
			autocomplete="off"
			error={form.fields.name}
		/>
	{/if}
	<RoleChoices bind:value={role} {roles} error={form.fields.role} locked={user?.takeOverLocked} />
	{#if limited}
		<ProjectsChoice
			{projects}
			bind:allProjects
			bind:projectIds
			legend="Projects the user sees"
			hint={help.fields.Users.Projects}
			allowAll={viewerAll}
			required
			locked={editable ? undefined : (user?.accessReason ?? 'Your projects cannot change this.')}
			error={form.fields.projects ?? form.fields.all_projects}
		/>
	{/if}
	{#if !user}
		<p class="text-xs text-muted">
			A temporary password is generated; the user replaces it at the first login.
		</p>
	{/if}
	<FormActions {form}>{submitLabel}</FormActions>
</form>
