import { graphql, query } from '#lib/graphql/client.js';
import type { PageLoad } from './$types';

const YearReview = graphql(`
	query YearReview(
		$ends: [Time!]!
		$monthly: [Time!]!
		$from: Time!
		$to: Time!
		$priorFrom: Time!
		$priorTo: Time!
		$now: Time!
		$windowFrom: Time!
		$windowTo: Time!
	) {
		ends: netWorthAt(times: $ends) {
			time
			netWorth { amount currency }
			invested { amount currency }
			estimated { amount currency }
			allocation { kind value { amount currency } }
			holdings { asset { id displayName kind } units value { amount currency } }
		}
		monthly: netWorthAt(times: $monthly) {
			time
			netWorth { amount currency }
			invested { amount currency }
		}
		gains: realizedGains(from: $from, to: $to) {
			currency
			dividends { amount currency }
			interest { amount currency }
			rent { amount currency }
			rentTax { amount currency }
			tradingGains { amount currency }
			total { amount currency }
			entries { time type amount { amount currency } asset { kind } }
		}
		prior: realizedGains(from: $priorFrom, to: $priorTo) {
			dividends { amount currency }
			interest { amount currency }
			rent { amount currency }
			rentTax { amount currency }
			tradingGains { amount currency }
			total { amount currency }
			entries { time type amount { amount currency } asset { kind } }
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
		movers: securityReturns(from: $windowFrom, to: $windowTo) {
			asset { id displayName kind }
			returns {
				realized { amount currency }
				income { amount currency }
				costs { amount currency }
				valueChange { amount currency }
				total { amount currency }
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
				fees { amount currency }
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
	// A year's window is (a second before 1 January, the end]: a booking
	// on New Year's Day at midnight belongs to the year, as it does for the
	// depots' returns, so the net worth points sit a second before.
	const windowFrom = new Date(from.getTime() - 1000);
	const priorWindowFrom = new Date(priorFrom.getTime() - 1000);
	// The net worth at every month's end up to the end, for the line.
	const monthly: Date[] = [windowFrom];
	for (let m = 1; m <= 12; m++) {
		const monthEnd = new Date(Date.UTC(year, m, 0, 23, 59, 59));
		if (monthEnd < end) monthly.push(monthEnd);
	}
	monthly.push(end);
	const data = await query(
		YearReview,
		{
			ends: [priorWindowFrom, windowFrom, end],
			monthly,
			from,
			to,
			priorFrom,
			priorTo: from,
			now: year === current ? now : to,
			windowFrom,
			windowTo: end
		},
		fetch
	);
	const expected = data.expectedFlows.filter(
		(f) => !f.booked && f.amount.amount > 0 && (f.schedule.type === 'INTEREST' || f.schedule.type === 'DIVIDEND')
	);
	return { year, current: year === current, end, ...data, expected };
};
