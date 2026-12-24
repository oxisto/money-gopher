import { graphql, query } from '#lib/graphql/client.js';
import type { PageLoad } from './$types';

const RealizedGains = graphql(`
	query RealizedGains($from: Time, $to: Time) {
		realizedGains(from: $from, to: $to) {
			from
			to
			currency
			dividends { amount currency }
			interest { amount currency }
			rent { amount currency }
			rentTax { amount currency }
			tradingGains { amount currency }
			total { amount currency }
			entries {
				id
				time
				type
				amount { amount currency }
				asset { id displayName kind }
				cashAccount { displayName }
				portfolio { displayName }
			}
		}
	}
`);

const ExpectedIncome = graphql(`
	query ExpectedIncome($from: Time!, $to: Time!) {
		expectedFlows(from: $from, to: $to) {
			date
			booked
			amount { amount currency }
			schedule {
				id
				displayName
				type
				cashAccount { id displayName }
				asset { id displayName kind }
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
	// Exclusive upper bound: the instant January 1 of the following year
	// begins, so December 31 is fully included.
	const from = new Date(Date.UTC(year, 0, 1));
	const to = new Date(Date.UTC(year + 1, 0, 1));
	const [{ realizedGains }, flows] = await Promise.all([
		query(RealizedGains, { from, to }, fetch),
		// The current year is not over: what the schedules still expect
		// to pay out until New Year's Eve is a forecast worth showing.
		year === current ? query(ExpectedIncome, { from: now, to }, fetch) : Promise.resolve(null)
	]);
	const expected = (flows?.expectedFlows ?? []).filter(
		(f) => !f.booked && f.amount.amount > 0 && (f.schedule.type === 'INTEREST' || f.schedule.type === 'DIVIDEND')
	);
	return { year, gains: realizedGains, expected };
};
