// After a change: what it did, then the page's data again.
import { invalidateAll } from '$app/navigation';
import { toast } from '#lib/toast.svelte.ts';

/** Shows the message when given and reloads the page's data without waiting for it. */
export function reloadAfter(message?: string): void {
	if (message) toast.show(message);

	// The change is done: a failed reload of the page is not a failed change.
	invalidateAll().catch(() => {});
}
