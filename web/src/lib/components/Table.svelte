<!--
@component
A table of rows: the columns name what each shows, the cell snippet draws a row's cell.
Every second row is shaded. Without rows it shows the empty snippet in an EmptyState.
- Every table is as tall as its rows and scrolls only sideways; `flat` has no box of its own
  (inside a Card or a Dialog); `compact` is denser. Cells are centred on their row; `top` starts
  them at its top, for rows of several lines (a log's body).
- `sort`: columns with a `sort` link their heading to the list sorted by them (aria-sort).
- `selected` (bindable, needs rowKey): a checkbox per row and one for all (mixed when some are
  checked); it empties when the rows change.
- `rowTone` tints a row (error, success, faded) and `rowTitle` is its tooltip; `selectedKey`
  marks the row shown elsewhere on the page; `headerless` keeps the headings for screen
  readers only.
- `busy`: the rows are being loaded (again, when a filter changed): faded under a running bar;
  without rows yet, the empty box says Loading… under it.
-->
<script lang="ts" generics="Row, Key extends string">
	import type { Snippet } from 'svelte';
	import EmptyState from './EmptyState.svelte';
	import LoadingBar from './LoadingBar.svelte';
	import { checkClasses } from './field.ts';
	import { cardClasses } from './surface.ts';
	import Icon from './Icon.svelte';
	import {
		columnSort,
		type RowTone,
		type SortDirection,
		type TableColumn,
		type TableSort
	} from './table.ts';

	type RowKey = string | number;

	type Props = {
		columns: TableColumn<Key>[];
		rows: Row[];
		cell: Snippet<[Row, TableColumn<Key>]>;
		empty?: Snippet;
		/** Its accessible name. */
		label?: string;
		rowKey?: (row: Row) => RowKey;
		compact?: boolean;
		/** Cells start at the top of their row, not its middle: rows of several lines (a log's body, a long value). */
		top?: boolean;
		flat?: boolean;
		headerless?: boolean;
		sort?: TableSort;
		selected?: ReadonlySet<RowKey>;
		/** The name of a row's checkbox, e.g. "Select TypeError: x is undefined". */
		selectLabel?: (row: Row) => string;
		rowTone?: (row: Row) => RowTone | undefined;
		rowTitle?: (row: Row) => string | undefined;
		selectedKey?: RowKey;
		busy?: boolean;
	};

	let {
		columns,
		rows,
		cell,
		empty,
		label,
		rowKey,
		compact = false,
		top = false,
		flat = false,
		headerless = false,
		sort,
		selected = $bindable(),
		selectLabel,
		rowTone,
		rowTitle,
		selectedKey,
		busy = false
	}: Props = $props();

	const box = $derived(flat ? 'overflow-x-auto' : `overflow-x-auto ${cardClasses}`);

	const padding = $derived(compact ? 'px-2.5 py-1.5' : 'px-3 py-2.5');

	// Several fill columns share the width the others leave equally.
	const fillShare = $derived.by(() => {
		const fills = columns.filter((column) => column.fill).length;

		return fills > 1 ? `${100 / fills}%` : undefined;
	});

	// Headings and cells are centred on their row (a two-line heading next to one line, a badge
	// beside a button); with top, cells start at the top.
	function columnClasses(column: TableColumn<Key>, heading = false) {
		return [
			padding,
			heading || !top ? 'text-left align-middle' : 'text-left align-top',
			column.number && 'text-right whitespace-nowrap tabular-nums',
			column.actions && 'w-[1%] whitespace-nowrap',
			column.fill && (fillShare ? 'max-w-0' : 'w-full max-w-0'),
			column.wideOnly && 'max-table:hidden'
		];
	}

	const headingClasses = $derived([
		'border-b border-border text-xs font-medium tracking-[.03em] text-muted uppercase'
	]);

	// Literal class names, so Tailwind builds them: a row's [odd, even] look, by its place in the rows.
	const stripe = '[&>*]:bg-[linear-gradient(var(--color-stripe),var(--color-stripe))]';
	const tones: Record<RowTone | 'plain', [string, string]> = {
		plain: ['', stripe],
		error: ['[&>*]:bg-row-error', '[&>*]:bg-row-error-even'],
		success: ['[&>*]:bg-row-success', '[&>*]:bg-row-success-even'],
		faded: ['opacity-50', `opacity-50 ${stripe}`]
	};

	function rowClasses(row: Row, index: number) {
		return [
			'border-b border-border last:border-b-0',
			selectedKey !== undefined && rowKey?.(row) === selectedKey
				? '[&>*]:bg-selected'
				: tones[rowTone?.(row) ?? 'plain'][index % 2]
		];
	}

	const sortIcons = {
		ascending: 'sortedAscending',
		descending: 'sortedDescending',
		none: 'sortable'
	} as const satisfies Record<SortDirection | 'none', string>;

	// Selection: every row's key, and how many of them are checked.
	const selectable = $derived(selected !== undefined && rowKey !== undefined);
	const keys = $derived(rowKey ? rows.map(rowKey) : []);
	const checkedCount = $derived(keys.filter((key) => selected?.has(key)).length);

	// A new set each time: the bound value changes, so the page sees it.
	function check(key: RowKey, checked: boolean) {
		const others = [...(selected ?? [])].filter((item) => item !== key);

		selected = new Set(checked ? [...others, key] : others);
	}

	// Other rows (another page, a filter): what was checked is no longer in view.
	let checkedRows: Row[] | undefined;

	$effect(() => {
		if (checkedRows !== undefined && rows !== checkedRows && selected?.size) {
			selected = new Set();
		}

		checkedRows = rows;
	});
</script>

{#if rows.length === 0 && busy}
	<!-- No rows yet: the running bar over the empty box, for every table alike. -->
	<div class="relative overflow-hidden rounded-note" aria-busy="true">
		<div class="absolute inset-x-0 top-0 z-10"><LoadingBar /></div>
		<EmptyState>Loading…</EmptyState>
	</div>
{:else if rows.length === 0 && empty}
	<EmptyState>{@render empty()}</EmptyState>
{:else}
	<div class={[box, 'relative']} aria-busy={busy || undefined}>
		{#if busy}
			<div class="absolute inset-x-0 top-0 z-10"><LoadingBar /></div>
		{/if}
		<table
			class={['w-full border-collapse transition-opacity', busy && 'opacity-50']}
			aria-label={label}
		>
			<thead class={headerless ? 'sr-only' : undefined}>
				<tr>
					{#if selectable}
						<th scope="col" class={[padding, headingClasses, 'w-[1%] pr-0 align-middle']}>
							<input
								type="checkbox"
								class={checkClasses.checkbox}
								aria-label="Select all"
								checked={keys.length > 0 && checkedCount === keys.length}
								{@attach (box: HTMLInputElement) => {
									box.indeterminate = checkedCount > 0 && checkedCount < keys.length;
								}}
								onchange={(event) =>
									(selected = event.currentTarget.checked ? new Set(keys) : new Set())}
							/>
						</th>
					{/if}
					{#each columns as column (column.key)}
						{@const state = column.sort && sort ? columnSort(column.sort, sort.current) : undefined}
						<th
							scope="col"
							aria-sort={state?.direction}
							class={[columnClasses(column, true), headingClasses, state?.direction && 'text-text']}
							style:width={column.fill ? fillShare : undefined}
						>
							{#if state && sort}
								<!-- eslint-disable svelte/no-navigation-without-resolve -- the list's own address -->
								<a
									href={sort.href(state.next)}
									title={state.direction ? 'Reverse the order' : `Sort by ${column.label}`}
									class={[
										'inline-flex items-center gap-1 rounded-control text-inherit no-underline focus-ring hover:text-text hover:no-underline',
										column.number && 'flex-row-reverse'
									]}
								>
									{column.label}
									<!-- Unsorted: dim, as both arrows are; sorted: its direction, strong. -->
									<span class={['flex', !state.direction && 'opacity-30']}>
										<Icon name={sortIcons[state.direction ?? 'none']} size={14} />
									</span>
								</a>
								<!-- eslint-enable svelte/no-navigation-without-resolve -->
							{:else}
								<!-- The buttons need no heading to be seen; screen readers still get one. -->
								<span class={column.actions ? 'sr-only' : undefined}>{column.label}</span>
							{/if}
						</th>
					{/each}
				</tr>
			</thead>
			<tbody>
				{#each rows as row, index (rowKey ? rowKey(row) : index)}
					{@const key = rowKey?.(row)}
					<tr
						class={rowClasses(row, index)}
						title={rowTitle?.(row)}
						aria-current={selectedKey !== undefined && key === selectedKey ? 'true' : undefined}
					>
						{#if selectable && key !== undefined}
							<td class={[padding, 'w-[1%] pr-0', top ? 'align-top' : 'align-middle']}>
								<input
									type="checkbox"
									class={checkClasses.checkbox}
									aria-label={selectLabel?.(row) ?? 'Select'}
									checked={selected?.has(key)}
									onchange={(event) => check(key, event.currentTarget.checked)}
								/>
							</td>
						{/if}
						{#each columns as column (column.key)}
							{#if column.rowHeader}
								<th
									scope="row"
									class={[columnClasses(column), 'w-[30%] font-normal break-all text-muted']}
								>
									{@render cell(row, column)}
								</th>
							{:else}
								<td
									class={[columnClasses(column), 'wrap-break-word']}
									style:width={column.fill ? fillShare : undefined}
								>
									{@render cell(row, column)}
								</td>
							{/if}
						{/each}
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
{/if}
