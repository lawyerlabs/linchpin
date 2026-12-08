import { api } from '#lib/api.ts';
import { financeBase as base } from "../api.ts";

export interface BankAccount {
	id: string;
	name: string;
	currency: string;
	gl_account_id?: string;
	is_active: boolean;
}

export interface Transaction {
	id: string;
	transaction_date: string;
	amount: string;
	description?: string;
	reference?: string;
	status: 'UNMATCHED' | 'MATCHED' | 'RECONCILED' | 'EXCLUDED';
	follow_up_status: string;
	matched_payment_id?: string;
 journal_entry_id?: string;
}

export interface ImportResult {
	committed: boolean;
	transactions_imported: number;
	duplicates_skipped: number;
	row_errors?: { row: number; message: string }[];
	preview_truncated?: boolean;
	preview?: { row: number; date: string; amount: string; description?: string; outcome: string; message?: string }[];
}

export interface PaymentSuggestion {
	payment_id: string;
	payment_number: string;
	amount: string;
	contact_name?: string;
	match_reason: string;
}

export interface ReconciliationInput {
	bank_account_id: string;
	statement_date: string;
	opening_balance: string;
	closing_balance: string;
}

export interface Reconciliation extends ReconciliationInput {
	id: string;
	status: 'IN_PROGRESS' | 'COMPLETED' | 'CANCELLED';
	statement_proof?: {
		ledger_balance: string;
		activity: string;
		transactions: Transaction[];
		outstanding_lines: { id: string; entry_number: string; entry_date: string; description: string; amount: string }[];
	};
}

const bank = (id: string) => '/bank-accounts/' + encodeURIComponent(id);
const transaction = (id: string) => '/bank-transactions/' + encodeURIComponent(id);
const reconciliation = (id: string) => '/bank-reconciliations/' + encodeURIComponent(id);

export const bankingApi = {
	accounts: (tenant: string) => api.requestModule<BankAccount[]>('GET', base(tenant) + '/bank-accounts'),
 createAccount: (tenant: string, input: { name: string; account_number: string; currency: string; gl_account_id?: string }) =>
  api.requestModule<BankAccount>('POST', base(tenant) + '/bank-accounts', input),
	transactions: (tenant: string, account: string) =>
		api.requestModule<Transaction[]>('GET', base(tenant) + bank(account) + '/transactions'),
	statement: (tenant: string, account: string, file: File, preview: boolean) => {
		const form = new FormData();
		form.append('file', file);
		return api.requestModule<ImportResult>('POST', base(tenant) + bank(account) + `/import?dry_run=${preview}`, form);
	},
	categorize: (tenant: string, account: string, ids: string[], glAccount: string) =>
		api.requestModule('POST', base(tenant) + '/bank-transactions/categorize', {
			bank_account_id: account, transaction_ids: ids, gl_account_id: glAccount
		}),
	suggestions: (tenant: string, id: string) =>
		api.requestModule<PaymentSuggestion[]>('GET', base(tenant) + transaction(id) + '/match-suggestions'),
	matchPayment: (tenant: string, id: string, payment: string) =>
		api.requestModule('POST', base(tenant) + transaction(id) + '/match', { payment_id: payment }),
	matchJournal: (tenant: string, id: string, entryNumber: string) =>
		api.requestModule('POST', base(tenant) + transaction(id) + '/match-journal', { journal_number: entryNumber }),
 unlinkPayment: (tenant: string, id: string) =>
  api.requestModule('DELETE', base(tenant) + transaction(id) + '/match'),
 journalSource: (tenant: string, id: string) =>
  api.requestModule<{source_type?: string}>('GET', base(tenant) + '/journal-entries/' + encodeURIComponent(id)),
 unlinkJournal: (tenant: string, id: string, reason: string) =>
  api.requestModule('DELETE', base(tenant) + transaction(id) + '/match-journal', { reason }),
 uncategorize: (tenant: string, id: string, reason: string) =>
  api.requestModule('POST', base(tenant) + '/bank-transactions/uncategorize', { transaction_ids: [id], reason }),
	reconciliations: (tenant: string, account: string) =>
		api.requestModule<Reconciliation[]>('GET', base(tenant) + '/bank-reconciliations?bank_account_id=' + encodeURIComponent(account)),
	createReconciliation: (tenant: string, input: ReconciliationInput) =>
		api.requestModule<Reconciliation>('POST', base(tenant) + '/bank-reconciliations', input),
	editReconciliation: (tenant: string, id: string, input: ReconciliationInput) =>
		api.requestModule<Reconciliation>('PUT', base(tenant) + reconciliation(id), input),
	previewReconciliation: (tenant: string, id: string) =>
		api.requestModule<Reconciliation>('GET', base(tenant) + reconciliation(id) + '?preview=true'),
	completeReconciliation: (tenant: string, id: string, lines: string[]) =>
		api.requestModule<Reconciliation>('POST', base(tenant) + reconciliation(id) + '/complete', { outstanding_line_ids: lines })
};
