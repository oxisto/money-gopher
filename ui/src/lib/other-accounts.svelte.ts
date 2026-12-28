import { graphql, query } from '#lib/graphql/client.js';

// The accounts of the other people this login may see: the far side of a
// transfer between people, money handed to a household or back.

const OtherAccounts = graphql(`
	query OtherAccounts {
		me {
			activePerson { id }
			persons { id displayName cashAccounts { id displayName currency kind } }
		}
	}
`);

export interface OtherAccount {
	id: string;
	displayName: string;
	currency: string;
}

export interface OtherPerson {
	id: string;
	displayName: string;
	accounts: OtherAccount[];
}

export const others = $state<{ persons: OtherPerson[] }>({ persons: [] });

/** Loads them afresh: the active person may have changed since. */
export async function loadOtherAccounts(): Promise<void> {
	try {
		const data = await query(OtherAccounts, {});
		const active = data.me.activePerson?.id;
		others.persons = data.me.persons
			.filter((p) => p.id !== active && p.cashAccounts.length > 0)
			.map((p) => ({ id: p.id, displayName: p.displayName, accounts: p.cashAccounts }));
	} catch {
		others.persons = [];
	}
}

/** "Household · Baukonto" for an account of another person, else ''. */
export function otherAccountName(id: string): string {
	for (const p of others.persons) {
		const a = p.accounts.find((a) => a.id === id);
		if (a) return `${p.displayName} · ${a.displayName}`;
	}
	return '';
}
