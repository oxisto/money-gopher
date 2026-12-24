import { graphql, query } from '#lib/graphql/client.js';
import type { PageLoad } from './$types';

const Sales = graphql(`
	query Sales($from: Time, $to: Time) {
		realizedGains(from: $from, to: $to) {
			currency
			tradingGains { amount currency }
			entries {
				id
				time
				type
				amount { amount currency }
				units
				proceeds { amount currency }
				costBasis { amount currency }
				fees { amount currency }
				taxes { amount currency }
				asset { id displayName kind }
				portfolio { id displayName }
			}
		}
	}
`);

/** The year shown, from ?year=; defaults to the current one. */
export const load: PageLoad = async ({ fetch, url }) => {
	const now = new Date();
	const current = now.getFullYear();
	const param = Number(url.searchParams.get('year'));
	const year = Number.isInteger(param) && param > 1900 && param <= current ? param : current;
	const from = new Date(Date.UTC(year, 0, 1));
	const to = new Date(Date.UTC(year + 1, 0, 1));
	const { realizedGains } = await query(Sales, { from, to }, fetch);
	// Only the sales, newest first, with the detail every sale carries.
	const sales = realizedGains.entries
		.filter((e) => e.type === 'SELL' && e.proceeds && e.costBasis && e.fees && e.taxes)
		.map((e) => ({
			id: e.id,
			time: e.time,
			asset: e.asset,
			portfolio: e.portfolio,
			units: e.units ?? 0,
			proceeds: e.proceeds!,
			costBasis: e.costBasis!,
			fees: e.fees!,
			taxes: e.taxes!,
			net: e.amount
		}));
	return { year, currency: realizedGains.currency, total: realizedGains.tradingGains, sales };
};
