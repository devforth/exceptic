// The viewer's session (get_session), read by the app's layout and shared with every page and
// component; the layout renders a page only once it is known, so pages read `session.current`.
import type { Out } from '#lib/api/client.ts';

export type Session = Out<'get_session'>;

let source: () => Session | undefined = () => undefined;

export const session = {
	/** The session of the page shown; only inside the app's layout, which renders a page once it is known. */
	get current(): Session {
		const known = source();

		if (!known) throw new Error('the session is not known yet');

		return known;
	},
	/** The session when known (the login page has none). */
	get value(): Session | undefined {
		return source();
	},
	/** The layout gives where it reads the session. */
	set(read: () => Session | undefined) {
		source = read;
	}
};

/** A temporary password opens only the account page, where the user chooses one. */
export function lockedOut(current: Session | undefined, routeID: string | null): boolean {
	return (current?.user.must_change_password ?? false) && routeID !== '/(app)/account';
}
