<!--
@component
The actions of a table row behind one "⋯" button: a menu of links and buttons, given as data.
Keyboard: the arrows move (and wrap), Home and End go to the ends, Esc closes it and returns to
the button, Tab closes it; a click outside, scrolling or resizing close it too. An item with a
confirmation asks in a ConfirmDialog first; a disabled item stays in the list (arrows reach it)
and says why under its label. The menu is fixed under the button (above it when
there is no room below), so a table's scroll box does not cut it. With text it is a menu
button of its own (Ignore ▾ of an issue) instead of the "⋯".
-->
<script lang="ts">
	import { errorMessage } from '#lib/api/client.ts';
	import { movedIndex } from '#lib/roving.ts';
	import { toast } from '#lib/toast.svelte.ts';
	import Button from './Button.svelte';
	import type { ButtonVariant } from './button.ts';
	import type { ConfirmedAction, Confirmation } from './confirm.ts';
	import ConfirmDialog from './ConfirmDialog.svelte';
	import Icon from './Icon.svelte';
	import type { MenuItem } from './menu.ts';
	import { Popup } from './popup.svelte.ts';
	import { popupClasses, popupItemClasses, popupItemTones } from './surface.ts';

	type Props = {
		/** What the actions are for, e.g. "Actions for backend": the button's and menu's name. */
		label: string;
		items: MenuItem[];
		/** The button's text, with a chevron: a labeled menu button instead of "⋯". */
		text?: string;
		/** The labeled button's look. */
		variant?: ButtonVariant;
		/** Nothing to act on yet (no issue checked): the button is off. */
		disabled?: boolean;
		/** The labeled button's tooltip: why it is off. */
		title?: string;
	};

	let { label, items, text, variant = 'default', disabled = false, title }: Props = $props();

	const menuId = $props.id();

	let toggleBox: HTMLElement;
	let menu: HTMLElement | undefined = $state();

	// The item whose confirmation is asked.
	let asked: { confirm: Confirmation; action: ConfirmedAction } | undefined = $state();
	let asking = $state(false);

	const popup = new Popup(
		() => ({ control: toggleBox.querySelector('button'), popup: menu, inside: [menu, toggleBox] }),
		{ align: 'right' }
	);
	const menuItems = () => [...(menu?.querySelectorAll<HTMLElement>('[role="menuitem"]') ?? [])];

	async function show() {
		await popup.show();
		menuItems()[0]?.focus();
	}

	const close = (focusButton: boolean) => popup.close(focusButton);

	function keydown(event: KeyboardEvent) {
		if (popup.escape(event)) return;

		if (event.key === 'Tab') {
			close(false);

			return;
		}

		const list = menuItems();
		const index = movedIndex(
			event.key,
			list.indexOf(document.activeElement as HTMLElement),
			list.length,
			'vertical'
		);

		if (index !== undefined) {
			event.preventDefault();
			list[index].focus();
		}
	}

	async function choose(item: MenuItem) {
		// Back on the button first: a dialog returns the focus where it was when it opened.
		close(true);

		if (!item.action) return;

		if (item.confirm) {
			asked = { confirm: item.confirm, action: item.action };
			asking = true;
		} else {
			try {
				await item.action();
			} catch (failure) {
				// Without a confirmation there is no dialog to show it in.
				toast.show(errorMessage(failure), 'error');
			}
		}
	}

	const itemClasses = [
		popupItemClasses,
		'w-full gap-2.5 text-left no-underline hover:no-underline focus-ring [--focus-offset:-2px]'
	];
</script>

{#snippet content(item: MenuItem)}
	<span class={item.danger ? undefined : 'text-muted'}><Icon name={item.icon} size={16} /></span>
	{item.label}
{/snippet}

{#snippet disabledItem(item: MenuItem & { disabled: string }, index: number)}
	{@const reasonId = `${menuId}-reason-${index}`}
	<div
		role="menuitem"
		tabindex="-1"
		aria-disabled="true"
		aria-describedby={reasonId}
		class={[itemClasses, 'text-muted']}
	>
		<span><Icon name={item.icon} size={16} /></span>
		<span class="flex flex-col">
			{item.label}
			<span id={reasonId} class="text-xs whitespace-normal">{item.disabled}</span>
		</span>
	</div>
{/snippet}

<span bind:this={toggleBox} class="inline-flex">
	{#if text}
		<Button
			{variant}
			{disabled}
			{title}
			popup="menu"
			expanded={popup.open}
			onclick={() => (popup.open ? close(false) : show())}
		>
			<span class="inline-flex items-center gap-1">
				{text}<Icon name="expand" size={14} />
			</span>
		</Button>
	{:else}
		<Button
			variant="menu"
			icon="more"
			title={label}
			popup="menu"
			expanded={popup.open}
			onclick={() => (popup.open ? close(false) : show())}
		/>
	{/if}
</span>

{#if popup.open}
	<div
		bind:this={menu}
		role="menu"
		aria-label={label}
		tabindex="-1"
		data-popup
		class={[
			popupClasses,
			'fixed z-40 min-w-[200px] text-text',
			'transition-[opacity,translate] duration-120 motion-reduce:transition-none starting:-translate-y-1 starting:opacity-0'
		]}
		style:top="{popup.place.top}px"
		style:left="{popup.place.left}px"
		onkeydown={keydown}
	>
		{#each items as item, index (item.label)}
			{#if item.separatorBefore}
				<hr class="my-1 border-border" />
			{/if}
			{@const tone = item.danger
				? [popupItemTones.danger, 'focus-visible:bg-error-bg']
				: [popupItemTones.plain, 'text-text focus-visible:bg-accent-soft']}
			{#if item.disabled}
				{@render disabledItem(item, index)}
			{:else if item.href}
				<!-- eslint-disable svelte/no-navigation-without-resolve -- callers pass resolved paths -->
				<a
					role="menuitem"
					tabindex="-1"
					href={item.href}
					class={[itemClasses, 'cursor-pointer', tone]}
					onclick={() => close(false)}
				>
					{@render content(item)}
				</a>
				<!-- eslint-enable svelte/no-navigation-without-resolve -->
			{:else}
				<button
					type="button"
					role="menuitem"
					tabindex="-1"
					class={[itemClasses, 'cursor-pointer', tone]}
					onclick={() => choose(item)}
				>
					{@render content(item)}
				</button>
			{/if}
		{/each}
	</div>
{/if}

{#if asked}
	<ConfirmDialog bind:open={asking} {...asked.confirm} onconfirm={asked.action} />
{/if}
