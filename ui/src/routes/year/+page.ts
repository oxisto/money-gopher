import { graphql, query } from '#lib/graphql/client.js';
import type { PageLoad } from './$types';

const YearReview = graphql(`
	query YearReview(
		$times: [Time!]!
		$from: Time!
		$to: Time!
		$priorFrom: Time!
		$priorTo: Time!
		$now: Time!
	) {
		points: netWorthAt(times: $times) {
			time
			netWorth { amount currency }
			invested { amount currency }
			estimated { amount currency }
		}
		gains: realizedGains(from: $from, to: $to) {
			currency
			dividends { amount currency }
			interest { amount currency }
			tradingGains { amount currency }
			total { amount currency }
		}
		prior: realizedGains(from: $priorFrom, to: $priorTo) {
			dividends { amount currency }
			interest { amount currency }
			tradingGains { amount currency }
			total { amount currency }
		}
		portfolios {
			id
			displayName
			snapshot {
				totalMarketValue { amount currency }
				returnsByYear {
					from
					to
					realized { amount currency }
					income { amount currency }
					costs { amount currency }
					valueChange { amount currency }
					total { amount currency }
					timeWeightedReturn
				}
			}
		}
		cashAccounts {
			id
			displayName
			kind
			estimated
			currency
			transactions {
				time
				type
				cashDelta { amount currency }
				taxes { amount currency }
			}
		}
		expectedFlows(from: $now, to: $to) {
			date
			booked
			amount { amount currency }
			schedule { id displayName type }
		}
	}
`);

/** The year reviewed, from ?year=; defaults to the current one. */
export const load: PageLoad = async ({ fetch, url }) => {
	const now = new Date();
	const current = now.getFullYear();
	const param = Number(url.searchParams.get('year'));
	const year = Number.isInteger(param) && param > 1900 && param <= current ? param : current;
	const from = new Date(Date.UTC(year, 0, 1));
	const to = new Date(Date.UTC(year + 1, 0, 1));
	const priorFrom = new Date(Date.UTC(year - 1, 0, 1));
	// The year's last instant is New Year's Day at midnight; for the
	// running year the books only go up to now.
	const end = to > now ? now : to;
	const data = await query(
		YearReview,
		{ times: [priorFrom, from, end], from, to, priorFrom, priorTo: from, now: year === current ? now : to },
		fetch
	);
	const expected = data.expectedFlows.filter(
		(f) => !f.booked && f.amount.amount > 0 && (f.schedule.type === 'INTEREST' || f.schedule.type === 'DIVIDEND')
	);
	return { year, current: year === current, end, ...data, expected };
};
