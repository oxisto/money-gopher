import { graphql, query } from '#lib/graphql/client.js';
import { ActivityTransaction, ScheduleFields } from '#lib/graphql/documents.js';
import type { PageLoad } from './$types';

const CashAccountDetail = graphql(
	`
		query CashAccountDetail($id: ID!) {
			cashAccount(id: $id) {
			id
			displayName
			kind
			estimated
			declaredBalance { amount currency }
			declaredAt
			currency
			iban
			reference
			balance { amount currency }
			ledgerBalance { amount currency }
				transactions { ...ActivityTransaction }
				schedules { ...ScheduleFields }
				suggestedSchedules {
					name incoming interval dayOfMonth start lastSeen count variable covered
					steps { from amount { amount currency } }
				}
			}
			securities { id displayName }
			assets { id displayName }
			cashAccounts { id displayName currency kind }
		}
	`,
	[ActivityTransaction, ScheduleFields]
);

const loadCashAccount = (fetchFn: typeof fetch, id: string) =>
	query(CashAccountDetail, { id }, fetchFn);

export type CashAccountData = Awaited<ReturnType<typeof loadCashAccount>>;

// Not awaited: the page renders at once and fills in (see Deferred).
export const load: PageLoad = ({ fetch, params }) => ({
	id: params.id,
	account: loadCashAccount(fetch, params.id)
});
