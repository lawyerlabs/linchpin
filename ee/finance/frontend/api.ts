// Finance API client. DTOs live here, not in core: the core build must not carry them.
// Transport (auth, refresh, errors) is ApiClient.requestModule; money fields arrive as Decimal.
import Decimal from 'decimal.js';
import { api } from '#lib/api.ts';

export type AccountType = 'ASSET' | 'LIABILITY' | 'EQUITY' | 'REVENUE' | 'EXPENSE';
export type JournalEntryStatus = 'DRAFT' | 'POSTED' | 'VOIDED';

export interface Account {
	id: string;
	code: string;
	name: string;
	account_type: AccountType;
	parent_id?: string | null;
	is_active: boolean;
	is_system: boolean;
	description?: string;
}

export interface AccountInput {
	code: string;
	name: string;
	account_type: AccountType;
	parent_id?: string | null;
	description?: string;
}

export interface JournalEntryLine {
	id: string;
	account_id: string;
	description?: string;
	debit_amount: Decimal;
	credit_amount: Decimal;
	currency: string;
}

export interface JournalEntry {
	id: string;
	entry_number: string;
	entry_date: string;
	description: string;
	reference?: string;
	status: JournalEntryStatus;
	requires_evidence: boolean;
	lines: JournalEntryLine[];
	post_reason?: string;
	void_reason?: string;
}

export interface JournalEntryLineInput {
	account_id: string;
	description?: string;
	debit_amount: string;
	credit_amount: string;
}

export interface JournalEntryInput {
	entry_date: string;
	description: string;
	reference?: string;
	requires_evidence?: boolean;
	lines: JournalEntryLineInput[];
}

export interface AccountBalance {
	account_id: string;
	account_code: string;
	account_name: string;
	account_type: AccountType;
	debit_balance: Decimal;
	credit_balance: Decimal;
	net_balance: Decimal;
}

export interface TrialBalance {
	as_of_date: string;
	accounts: AccountBalance[];
	total_debits: Decimal;
	total_credits: Decimal;
	is_balanced: boolean;
}

const base = (tenantId: string) => `/api/v1/tenants/${encodeURIComponent(tenantId)}/modules/finance`;

export const financeApi = {
	listAccounts: (tenantId: string) =>
		api.requestModule<Account[]>('GET', `${base(tenantId)}/accounts`),
	getAccount: (tenantId: string, id: string) =>
		api.requestModule<Account>('GET', `${base(tenantId)}/accounts/${encodeURIComponent(id)}`),
	createAccount: (tenantId: string, input: AccountInput) =>
		api.requestModule<Account>('POST', `${base(tenantId)}/accounts`, input),
	updateAccount: (tenantId: string, id: string, input: AccountInput) =>
		api.requestModule<Account>('PUT', `${base(tenantId)}/accounts/${encodeURIComponent(id)}`, input),
	deleteAccount: (tenantId: string, id: string) =>
		api.requestModule<void>('DELETE', `${base(tenantId)}/accounts/${encodeURIComponent(id)}`),

	listJournalEntries: (tenantId: string) =>
		api.requestModule<JournalEntry[]>('GET', `${base(tenantId)}/journal-entries`),
	createJournalEntry: (tenantId: string, input: JournalEntryInput) =>
		api.requestModule<JournalEntry>('POST', `${base(tenantId)}/journal-entries`, input),
	postJournalEntry: (tenantId: string, id: string, reason: string) =>
		api.requestModule<JournalEntry>('POST', `${base(tenantId)}/journal-entries/${encodeURIComponent(id)}/post`, { reason }),
	voidJournalEntry: (tenantId: string, id: string, reason: string) =>
		api.requestModule<JournalEntry>('POST', `${base(tenantId)}/journal-entries/${encodeURIComponent(id)}/void`, { reason }),

	trialBalance: (tenantId: string, asOfDate: string) =>
		api.requestModule<TrialBalance>('GET', `${base(tenantId)}/reports/trial-balance?as_of_date=${encodeURIComponent(asOfDate)}`)
};
