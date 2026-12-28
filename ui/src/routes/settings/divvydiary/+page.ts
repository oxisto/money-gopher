import { graphql, query } from '#lib/graphql/client.js';
import type { PageLoad } from './$types';

export const DivvyDiarySettings = graphql(`
	query DivvyDiarySettings {
		divvyDiary {
			configured
			portfolios { id name }
			error
		}
		portfolios { id displayName divvyDiaryPortfolioID }
	}
`);

export const load: PageLoad = async ({ fetch }) => query(DivvyDiarySettings, {}, fetch);
