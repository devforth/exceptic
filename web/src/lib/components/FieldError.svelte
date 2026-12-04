<!--
@component
The error the server gave a field, under it; the field names it in aria-describedby as `{id}-error`.
-->
<script lang="ts">
	import type { ClassValue } from 'svelte/elements';

	let { id, error, class: extra }: { id: string; error?: string; class?: ClassValue } = $props();
</script>

{#if error}<p id="{id}-error" class={['text-xs text-error', extra]}>{error}</p>{/if}
