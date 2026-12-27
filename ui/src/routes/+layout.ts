import { query } from '#lib/graphql/client.js';
import { LayoutQuery } from '#lib/graphql/documents.js';
import type { LayoutLoad } from './$types';

// The UI is a pure SPA; rendering happens only in the browser.
export const ssr = false;
export const prerender = false;

export const load: LayoutLoad = async ({ fetch, url, untrack }) => {
	// /login has no session to load anything with. Untracked: reading the
	// path would make SvelteKit rerun this load, and wait for it, on every
	// click; the sidebar only needs reloading after a change (refreshAll).
	if (untrack(() => url.pathname) === '/login') return { shell: null };
	return { shell: await query(LayoutQuery, {}, fetch) };
};
