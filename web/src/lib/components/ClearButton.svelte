<!--
@component
The × inside a field that clears it (SearchField, DateRange); label is its name and tooltip. The
field leaves room for it with pr-8.
-->
<script lang="ts">
	import { inFieldButtonClasses } from './field.ts';

	let { label, onclick }: { label: string; onclick: () => void } = $props();
</script>

<button type="button" class={inFieldButtonClasses} title={label} aria-label={label} {onclick}>
	×
</button>
