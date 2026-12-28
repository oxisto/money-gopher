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

const AnnouncedDividends = graphql(`
	query AnnouncedDividends($from: Time!, $to: Time!) {
		announcedDividends(from: $from, to: $to) {
			payDate
			booked
			forecast
			basis
			amount { amount currency }
			asset { id displayName kind }
		}
	}
`);

/**
 * A payment still expected this year, from a schedule or announced at
 * DivvyDiary, in one shape for the tiles, the bars and the list.
 */
export interface Expected {
	key: string;
	date: Date;
	amount: { amount: number; currency: string };
	type: 'DIVIDEND' | 'INTEREST';
	rent: boolean;
	name: string;
	note: string;
	href: string;
}

const DAY = 24 * 60 * 60 * 1000;

/** How an announced dividend's amount after tax was estimated. */
const netNote = {
	PAST_PAYOUTS: 'after tax, as its past payouts',
	DIVVYDIARY_TAX: "after DivvyDiary's tax rate",
	GROSS: 'before tax'
} as const;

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
	const [{ realizedGains }, flows, announced] = await Promise.all([
		query(RealizedGains, { from, to }, fetch),
		// The current year is not over: what the schedules still expect
		// to pay out until New Year's Eve is a forecast worth showing, and
		// so are the dividends DivvyDiary has announced.
		year === current ? query(ExpectedIncome, { from: now, to }, fetch) : Promise.resolve(null),
		year === current ? query(AnnouncedDividends, { from: now, to }, fetch) : Promise.resolve(null)
	]);
	const dividends: Expected[] = (announced?.announcedDividends ?? [])
		.filter((d) => !d.booked && d.amount.amount > 0)
		.map((d) => ({
			key: `dd:${d.asset.id}:${d.payDate.toISOString()}`,
			date: d.payDate,
			amount: d.amount,
			type: 'DIVIDEND',
			rent: false,
			name: d.asset.displayName,
			note: `${d.forecast ? 'estimated by DivvyDiary' : 'announced'} · ${netNote[d.basis]}`,
			href: `/holdings/${d.asset.id}`
		}));
	// An announcement replaces a schedule's estimate of the same dividend.
	const announcedNear = (assetID: string | undefined, date: Date) =>
		!!assetID &&
		dividends.some((d) => d.key.startsWith(`dd:${assetID}:`) && Math.abs(d.date.getTime() - date.getTime()) <= 20 * DAY);
	const scheduled: Expected[] = (flows?.expectedFlows ?? [])
		.filter((f) => !f.booked && f.amount.amount > 0 && (f.schedule.type === 'INTEREST' || f.schedule.type === 'DIVIDEND'))
		.filter((f) => !(f.schedule.type === 'DIVIDEND' && announcedNear(f.schedule.asset?.id, f.date)))
		.map((f) => ({
			key: f.schedule.id + f.date.toISOString(),
			date: f.date,
			amount: f.amount,
			type: f.schedule.type as 'DIVIDEND' | 'INTEREST',
			rent: f.schedule.asset?.kind === 'PROPERTY',
			name: f.schedule.displayName,
			note: `${f.schedule.asset?.displayName ?? f.schedule.cashAccount.displayName} · from the schedule, not booked yet`,
			href: `/cash-accounts/${f.schedule.cashAccount.id}`
		}));
	const expected = [...scheduled, ...dividends].sort((a, b) => a.date.getTime() - b.date.getTime());
	return { year, gains: realizedGains, expected };
};
