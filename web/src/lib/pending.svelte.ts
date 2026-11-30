// The part of a list page that loads after the page shows: its load returns that part's promise
// unawaited, so the page and its filters show at once (the first load too) while a slow search
// runs, and the last result stays shown while the next one loads.

export class Pending<T> {
	value: T | undefined = $state();
	loading = $state(true);
	failure: unknown = $state();

	/** Call while a component starts: promise is read again whenever the page's data changes. */
	constructor(promise: () => Promise<T>) {
		$effect(() => {
			const current = promise();
			let live = true;

			this.loading = true;
			this.failure = undefined;
			current.then(
				(value) => {
					if (!live) return;
					this.value = value;
					this.failure = undefined;
					this.loading = false;
				},
				(failure: unknown) => {
					if (!live) return;
					this.failure = failure;
					this.loading = false;
				}
			);

			return () => {
				live = false;
			};
		});
	}
}
