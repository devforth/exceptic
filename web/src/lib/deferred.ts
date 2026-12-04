// Every load of the app returns its data unawaited, so a page shows at once (the first load too)
// and its requests never hold the app back; the page renders it through Loaded, which shows the
// loading, a refusal (as the error page would) or a redirect.

/** Wraps a load: its result becomes `{ loaded }`, the promise of what it returned. */
export function deferred<Event, Data>(
	load: (event: Event) => Promise<Data>
): (event: Event) => { loaded: Promise<Data> } {
	return (event) => {
		const loaded = load(event);

		// Loaded handles a failure; this only keeps one that comes before it subscribes from
		// being reported as unhandled.
		loaded.catch(() => {});

		return { loaded };
	};
}

/** A page's load that is its requests, by the name the page reads each under: they start side by
 * side and the page gets them once all have answered. */
export function loads<Event, Requests extends Record<string, Promise<unknown>>>(
	requests: (event: Event) => Requests
): (event: Event) => { loaded: Promise<{ [Name in keyof Requests]: Awaited<Requests[Name]> }> } {
	return deferred(async (event: Event) => {
		const started = Object.entries(requests(event));
		const answers = await Promise.all(started.map(([, request]) => request));

		return Object.fromEntries(started.map(([name], index) => [name, answers[index]])) as {
			[Name in keyof Requests]: Awaited<Requests[Name]>;
		};
	});
}

/** What a page component gets from its load's `{ loaded }`. */
export type LoadedData<Data extends { loaded: Promise<unknown> }> = Awaited<Data['loaded']>;
