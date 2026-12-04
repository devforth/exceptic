import { reader } from '#lib/api/client.ts';
import type { LayoutLoad } from './$types';

/** Who is logged in, for the menu; read again after each navigation (app:session). Unawaited, so
 * the app shows at once; the layout renders the page once it is known. */
export const load: LayoutLoad = ({ depends, fetch }) => {
	depends('app:session');

	const session = reader(fetch).get('get_session');

	session.catch(() => {});

	return { session };
};
