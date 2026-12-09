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

// The client parses only some money keys to Decimal (e.g. not "cash" or "sales"); format via String().
export type Money = Decimal | string;

export interface DashboardMonth {
	month: string;
	start_date: string;
	end_date: string;
	partial: boolean;
	// null when the section is withheld (see FinanceDashboard.restricted)
	revenue: Money | null;
	expenses: Money | null;
	net_income: Money | null;
	net_cash: Money | null;
}

export type DashboardSection = 'income' | 'cash' | 'receivables' | 'payables' | 'top_customers' | 'recent_activity';

export interface FinanceDashboard {
	as_of_date: string;
	start_date: string;
	currency: string;
	cards: { cash: Money | null; receivables: Money | null; payables: Money | null; overdue_receivables: Money | null; net_income_mtd: Money | null };
	months: DashboardMonth[];
	top_customers: { contact_id: string; contact_name: string; sales: Money }[] | null;
	recent_activity: { entry_id: string; entry_number: string; entry_date: string; description: string; source_type: string; status: JournalEntryStatus; amount: Money }[] | null;
	// Sections withheld because they would include entries on matters the caller can't see.
	restricted: DashboardSection[];
}

export interface CashForecastWeek {
	week: number;
	start_date: string;
	end_date: string;
	opening_cash: Money;
	receipts: Money;
	payments: Money;
	expected_receipts: Money;
	expected_payments: Money;
	closing_cash: Money;
	closing_with_expected: Money;
}

export interface CashForecast {
	as_of_date: string;
	currency: string;
	opening_cash: Money;
	weeks: CashForecastWeek[];
}

export interface TrialBalance {
	as_of_date: string;
	accounts: AccountBalance[];
	total_debits: Decimal;
	total_credits: Decimal;
	is_balanced: boolean;
}

export type TaxCodeKind = 'TAXABLE' | 'ZERO_RATED' | 'EXEMPT' | 'OUT_OF_SCOPE';
export type TaxCodeAppliesTo = 'SALES' | 'PURCHASE' | 'BOTH';

export interface TaxCode {
	id: string;
	code: string;
	name: string;
	kind: TaxCodeKind;
	rate: Decimal;
	rate_history?: RatePeriod[];
	applies_to: TaxCodeAppliesTo;
	itc_percent: Decimal;
	is_active: boolean;
	is_system: boolean;
}

export interface RatePeriod {
	rate: Decimal;
	valid_from?: string;
	valid_to: string;
}

export interface TaxCodeDefaults {
	accounts: Record<string, string>;
	contacts: Record<string, string>;
}

export interface TaxCodeCreateInput {
	code: string;
	name: string;
	kind: TaxCodeKind;
	rate: string;
	applies_to: TaxCodeAppliesTo;
	itc_percent?: string;
}

export interface TaxCodeUpdateInput {
	name?: string;
	rate?: string;
	rate_effective_from?: string;
	applies_to?: TaxCodeAppliesTo;
	itc_percent?: string;
	is_active?: boolean;
}

export type InvoiceType = 'SALES' | 'PURCHASE' | 'CREDIT_NOTE' | 'PURCHASE_CREDIT_NOTE';
export type InvoiceStatus = 'DRAFT' | 'SENT' | 'PARTIALLY_PAID' | 'PAID' | 'OVERDUE' | 'VOIDED';
export type TaxTreatment = 'STANDARD' | 'REVERSE_CHARGE';

export interface InvoiceLine {
	id: string;
	invoice_id: string;
	line_number: number;
	description: string;
	quantity: Decimal;
	unit?: string;
	unit_price: Decimal;
	discount_percent: Decimal;
	tax_rate: Decimal;
	tax_treatment: TaxTreatment;
	line_subtotal: Decimal;
	line_tax: Decimal;
	line_total: Decimal;
	account_id?: string | null;
	tax_code_id?: string | null;
}

export interface Invoice {
	id: string;
	invoice_number: string;
	invoice_type: InvoiceType;
	contact_id: string;
	matter_id?: string | null;
	issue_date: string;
	due_date: string;
	currency: string;
	exchange_rate: Decimal;
	subtotal: Decimal;
	tax_amount: Decimal;
	total: Decimal;
	amount_paid: Decimal;
	status: InvoiceStatus;
	reference?: string;
	notes?: string;
	journal_entry_id?: string | null;
	created_at: string;
	lines: InvoiceLine[];
}

export interface InvoiceLineInput {
	description: string;
	quantity: string;
	unit?: string;
	unit_price: string;
	discount_percent?: string;
	tax_code_id?: string;
	tax_code?: string;
	account_id?: string;
	tax_treatment?: TaxTreatment;
}

export interface CreateInvoiceInput {
	invoice_type: InvoiceType;
	contact_id: string;
	matter_id?: string;
	issue_date?: string;
	due_date?: string;
	currency?: string;
	exchange_rate?: string;
	reference?: string;
	notes?: string;
	lines: InvoiceLineInput[];
}

export interface InvoiceFilter {
	type?: InvoiceType;
	status?: InvoiceStatus;
	matter_id?: string;
	contact_id?: string;
	from_date?: string;
	to_date?: string;
	search?: string;
}

// --- expenses ---
export type ExpenseStatus = 'DRAFT' | 'SUBMITTED' | 'APPROVED' | 'REJECTED' | 'POSTED';

export interface Expense {
	id: string;
	expense_number: string;
	expense_date: string;
	merchant: string;
	description: string;
	employee_id?: string;
	contact_id?: string;
	expense_account_id: string;
	payment_account_id: string;
	amount: Decimal;
	currency: string;
	exchange_rate: Decimal;
	base_amount: Decimal;
	requires_receipt: boolean;
	status: ExpenseStatus;
	journal_entry_id?: string;
	rejection_reason?: string;
	created_at: string;
	updated_at: string;
}

export interface CreateExpenseInput {
	expense_date: string;
	merchant: string;
	description?: string;
	expense_account_id: string;
	payment_account_id: string;
	amount: string;
	currency?: string;
	requires_receipt?: boolean;
}

export interface ExpenseReceipt {
	expense_id: string;
	document_id: string;
	matter_id: string;
	file_name: string;
	linked_by: string;
	linked_at: string;
}

export interface ExpenseFilter {
	status?: ExpenseStatus;
	limit?: number;
}

// --- quotes ---
export type QuoteStatus = 'DRAFT' | 'SENT' | 'ACCEPTED' | 'REJECTED' | 'EXPIRED' | 'CONVERTED';

export interface QuoteLine {
	id: string;
	quote_id: string;
	line_number: number;
	description: string;
	quantity: Decimal;
	unit?: string;
	unit_price: Decimal;
	discount_percent: Decimal;
	tax_rate: Decimal;
	line_subtotal: Decimal;
	line_tax: Decimal;
	line_total: Decimal;
	tax_code_id?: string | null;
}

export interface Quote {
	id: string;
	quote_number: string;
	contact_id: string;
	matter_id?: string | null;
	quote_date: string;
	valid_until?: string | null;
	status: QuoteStatus;
	currency: string;
	exchange_rate: Decimal;
	subtotal: Decimal;
	vat_amount: Decimal;
	total: Decimal;
	notes?: string;
	converted_to_invoice_id?: string | null;
	created_at: string;
	lines: QuoteLine[];
}

export interface QuoteLineInput {
	description: string;
	quantity: string;
	unit?: string;
	unit_price: string;
	discount_percent?: string;
	tax_rate?: string;
	tax_code_id?: string;
	tax_code?: string;
}

export interface CreateQuoteInput {
	contact_id: string;
	matter_id?: string;
	quote_date?: string;
	valid_until?: string;
	currency?: string;
	exchange_rate?: string;
	notes?: string;
	lines: QuoteLineInput[];
}

export interface CreditApplication {
	id: string;
	credit_note_id: string;
	invoice_id: string;
	amount: Decimal;
	applied_at: string;
	reversed_at?: string | null;
}

export interface CreditAllocation {
	invoice_id: string;
	amount: string;
}

export interface ApplyCreditInput {
	request_id: string;
	allocations: CreditAllocation[];
}

export type PaymentType = 'RECEIVED' | 'MADE';

export interface PaymentAllocation {
	id: string;
	payment_id: string;
	invoice_id: string;
	amount: Decimal;
	effective_date?: string | null;
}

export interface Payment {
	id: string;
	payment_number: string;
	payment_type: PaymentType;
	contact_id?: string | null;
	payment_date: string;
	amount: Decimal;
	currency: string;
	exchange_rate: Decimal;
	base_amount: Decimal;
	payment_method?: string | null;
	bank_account?: string | null;
	reference?: string | null;
	notes?: string | null;
	journal_entry_id?: string | null;
	reversal_of_payment_id?: string | null;
	reversed_by_payment_id?: string | null;
	reversed_at?: string | null;
	reversal_reason?: string | null;
	created_at: string;
	allocations: PaymentAllocation[];
}

export interface PaymentAllocationInput {
	invoice_id: string;
	amount: string;
}

export interface CreatePaymentInput {
	request_id?: string;
	payment_type: PaymentType;
	contact_id?: string;
	payment_date: string;
	amount: string;
	currency?: string;
	exchange_rate?: string;
	payment_method?: string;
	bank_account?: string;
	reference?: string;
	notes?: string;
	allocations?: PaymentAllocationInput[];
}

export interface ReversePaymentInput {
	payment_date: string;
	reason: string;
	reference?: string;
	notes?: string;
}

export interface PaymentFilter {
	type?: PaymentType;
	contact_id?: string;
	invoice_id?: string;
	from_date?: string;
	to_date?: string;
}

// --- recurring types ---
export type RecurringFrequency = 'WEEKLY' | 'BIWEEKLY' | 'MONTHLY' | 'QUARTERLY' | 'YEARLY';

export interface RecurringInvoiceLine {
	id: string;
	recurring_invoice_id: string;
	line_number: number;
	description: string;
	quantity: Decimal;
	unit: string;
	unit_price: Decimal;
	discount_percent: Decimal;
	tax_rate: Decimal;
	account_id?: string;
	tax_code_id?: string;
}

export interface RecurringInvoice {
	id: string;
	tenant_id: string;
	name: string;
	contact_id: string;
	contact_name?: string;
	matter_id?: string;
	invoice_type: string;
	currency: string;
	frequency: RecurringFrequency;
	start_date: string;
	next_generation_date: string;
	payment_terms_days: number;
	is_active: boolean;
	last_generated_at?: string;
	generated_count: number;
	lines: RecurringInvoiceLine[];
}

export interface RecurringGenerationResult {
	recurring_invoice_id: string;
	generated_invoice_id?: string;
	generated_invoice_number?: string;
	status: string;
	email_status?: string;
	error?: string;
}

const base = (tenantId: string) => `/api/v1/tenants/${encodeURIComponent(tenantId)}/modules/finance`;

export { base as financeBase };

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

	dashboard: (tenantId: string) =>
		api.requestModule<FinanceDashboard>('GET', `${base(tenantId)}/dashboard`),
	cashForecast: (tenantId: string, asOfDate: string) =>
		api.requestModule<CashForecast>('GET', `${base(tenantId)}/reports/cash-forecast?as_of_date=${encodeURIComponent(asOfDate)}`),
	trialBalance: (tenantId: string, asOfDate: string) =>
		api.requestModule<TrialBalance>('GET', `${base(tenantId)}/reports/trial-balance?as_of_date=${encodeURIComponent(asOfDate)}`),

	listTaxCodes: (tenantId: string, includeInactive = false) =>
		api.requestModule<TaxCode[]>('GET', `${base(tenantId)}/tax-codes${includeInactive ? '?include_inactive=true' : ''}`),
	getTaxCodeDefaults: (tenantId: string) =>
		api.requestModule<TaxCodeDefaults>('GET', `${base(tenantId)}/tax-codes/defaults`),
	createTaxCode: (tenantId: string, input: TaxCodeCreateInput) =>
		api.requestModule<TaxCode>('POST', `${base(tenantId)}/tax-codes`, input),
	updateTaxCode: (tenantId: string, id: string, input: TaxCodeUpdateInput) =>
		api.requestModule<TaxCode>('PUT', `${base(tenantId)}/tax-codes/${encodeURIComponent(id)}`, input),
	setAccountTaxCode: (tenantId: string, accountId: string, taxCodeId: string | null) =>
		api.requestModule<{ status: string }>('PUT', `${base(tenantId)}/accounts/${encodeURIComponent(accountId)}/tax-code`, { tax_code_id: taxCodeId }),

	listInvoices: (tenantId: string, filter?: InvoiceFilter) => {
		const params = new URLSearchParams();
		if (filter?.type) params.set('type', filter.type);
		if (filter?.status) params.set('status', filter.status);
		if (filter?.matter_id) params.set('matter_id', filter.matter_id);
		if (filter?.contact_id) params.set('contact_id', filter.contact_id);
		if (filter?.from_date) params.set('from_date', filter.from_date);
		if (filter?.to_date) params.set('to_date', filter.to_date);
		if (filter?.search) params.set('search', filter.search);
		const qs = params.toString();
		return api.requestModule<Invoice[]>('GET', `${base(tenantId)}/invoices${qs ? '?' + qs : ''}`);
	},
	getInvoice: (tenantId: string, id: string) =>
		api.requestModule<Invoice>('GET', `${base(tenantId)}/invoices/${encodeURIComponent(id)}`),
	createInvoice: (tenantId: string, input: CreateInvoiceInput) =>
		api.requestModule<Invoice>('POST', `${base(tenantId)}/invoices`, input),
	sendInvoice: (tenantId: string, id: string) =>
		api.requestModule<Invoice>('POST', `${base(tenantId)}/invoices/${encodeURIComponent(id)}/send`, {}),
	voidInvoice: (tenantId: string, id: string) =>
		api.requestModule<Invoice>('POST', `${base(tenantId)}/invoices/${encodeURIComponent(id)}/void`, {}),
	listCreditApplications: (tenantId: string, creditNoteId: string, includeReversed = false) =>
		api.requestModule<CreditApplication[]>('GET', `${base(tenantId)}/invoices/${encodeURIComponent(creditNoteId)}/credit-applications${includeReversed ? '?include_reversed=true' : ''}`),
	applyCredit: (tenantId: string, creditNoteId: string, input: ApplyCreditInput) =>
		api.requestModule<CreditApplication[]>('POST', `${base(tenantId)}/invoices/${encodeURIComponent(creditNoteId)}/credit-applications`, input),
	unapplyCredit: (tenantId: string, applicationId: string) =>
		api.requestModule<void>('DELETE', `${base(tenantId)}/credit-applications/${encodeURIComponent(applicationId)}`),
	listPayments: (tenantId: string, filter?: PaymentFilter) => {
		const params = new URLSearchParams();
		if (filter?.type) params.set('type', filter.type);
		if (filter?.contact_id) params.set('contact_id', filter.contact_id);
		if (filter?.invoice_id) params.set('invoice_id', filter.invoice_id);
		if (filter?.from_date) params.set('from_date', filter.from_date);
		if (filter?.to_date) params.set('to_date', filter.to_date);
		const qs = params.toString();
		return api.requestModule<Payment[]>('GET', `${base(tenantId)}/payments${qs ? '?' + qs : ''}`);
	},
	listUnallocatedPayments: (tenantId: string, type?: PaymentType) =>
		api.requestModule<Payment[]>('GET', `${base(tenantId)}/payments/unallocated${type ? '?type=' + type : ''}`),
	getPayment: (tenantId: string, id: string) =>
		api.requestModule<Payment>('GET', `${base(tenantId)}/payments/${encodeURIComponent(id)}`),
	createPayment: (tenantId: string, input: CreatePaymentInput) =>
		api.requestModule<Payment>('POST', `${base(tenantId)}/payments`, input),
	allocatePayment: (tenantId: string, id: string, input: PaymentAllocationInput) =>
		api.requestModule<Payment>('POST', `${base(tenantId)}/payments/${encodeURIComponent(id)}/allocate`, input),
	reversePayment: (tenantId: string, id: string, input: ReversePaymentInput) =>
		api.requestModule<{ original_payment: Payment; reversal_payment: Payment }>(
			'POST',
			`${base(tenantId)}/payments/${encodeURIComponent(id)}/reverse`,
			input
		),
	downloadInvoicePdf: (tenantId: string, id: string, invoiceNumber: string) =>
		api.downloadModuleFile(`${base(tenantId)}/invoices/${encodeURIComponent(id)}/pdf`, `${invoiceNumber}.pdf`),

	// --- quotes ---
	listQuotes: (tenantId: string, filter?: { status?: string; contact_id?: string; matter_id?: string }) => {
		const params = new URLSearchParams();
		if (filter?.status) params.set('status', filter.status);
		if (filter?.contact_id) params.set('contact_id', filter.contact_id);
		if (filter?.matter_id) params.set('matter_id', filter.matter_id);
		const qs = params.toString();
		return api.requestModule<Quote[]>('GET', `${base(tenantId)}/quotes${qs ? '?' + qs : ''}`);
	},
	getQuote: (tenantId: string, id: string) =>
		api.requestModule<Quote>('GET', `${base(tenantId)}/quotes/${encodeURIComponent(id)}`),
	createQuote: (tenantId: string, input: CreateQuoteInput) =>
		api.requestModule<Quote>('POST', `${base(tenantId)}/quotes`, input),
	updateQuote: (tenantId: string, id: string, input: CreateQuoteInput) =>
		api.requestModule<Quote>('PUT', `${base(tenantId)}/quotes/${encodeURIComponent(id)}`, input),
	sendQuote: (tenantId: string, id: string) =>
		api.requestModule<Quote>('POST', `${base(tenantId)}/quotes/${encodeURIComponent(id)}/send`, {}),
	acceptQuote: (tenantId: string, id: string) =>
		api.requestModule<Quote>('POST', `${base(tenantId)}/quotes/${encodeURIComponent(id)}/accept`, {}),
	rejectQuote: (tenantId: string, id: string) =>
		api.requestModule<Quote>('POST', `${base(tenantId)}/quotes/${encodeURIComponent(id)}/reject`, {}),
	convertQuote: (tenantId: string, id: string, input?: { issue_date?: string; due_date?: string; notes?: string }) =>
		api.requestModule<{ quote: Quote; invoice: Invoice }>('POST', `${base(tenantId)}/quotes/${encodeURIComponent(id)}/convert`, input ?? {}),

	// --- assets ---
	listAssets: (tenantId: string) =>
		api.requestModule<FixedAsset[]>('GET', `${base(tenantId)}/assets`),
	getAsset: (tenantId: string, id: string) =>
		api.requestModule<FixedAsset>('GET', `${base(tenantId)}/assets/${encodeURIComponent(id)}`),
	createAsset: (tenantId: string, input: CreateAssetInput) =>
		api.requestModule<FixedAsset>('POST', `${base(tenantId)}/assets`, input),
	updateAsset: (tenantId: string, id: string, input: CreateAssetInput) =>
		api.requestModule<FixedAsset>('PUT', `${base(tenantId)}/assets/${encodeURIComponent(id)}`, input),
	deleteAsset: (tenantId: string, id: string) =>
		api.requestModule<void>('DELETE', `${base(tenantId)}/assets/${encodeURIComponent(id)}`),
	activateAsset: (tenantId: string, id: string) =>
		api.requestModule<FixedAsset>('POST', `${base(tenantId)}/assets/${encodeURIComponent(id)}/activate`, {}),
	disposeAsset: (tenantId: string, id: string, input: DisposeAssetInput) =>
		api.requestModule<FixedAsset>('POST', `${base(tenantId)}/assets/${encodeURIComponent(id)}/dispose`, input),
	recordDepreciation: (tenantId: string, id: string, input: RecordDepreciationInput) =>
		api.requestModule<DepreciationEntry>('POST', `${base(tenantId)}/assets/${encodeURIComponent(id)}/depreciation`, input),
	listDepreciationHistory: (tenantId: string, id: string) =>
		api.requestModule<DepreciationEntry[]>('GET', `${base(tenantId)}/assets/${encodeURIComponent(id)}/depreciation`),
	listAssetCategories: (tenantId: string) =>
		api.requestModule<AssetCategory[]>('GET', `${base(tenantId)}/asset-categories`),
	createAssetCategory: (tenantId: string, input: CreateAssetCategoryInput) =>
		api.requestModule<AssetCategory>('POST', `${base(tenantId)}/asset-categories`, input),
	getAssetCategory: (tenantId: string, id: string) =>
		api.requestModule<AssetCategory>('GET', `${base(tenantId)}/asset-categories/${encodeURIComponent(id)}`),
	deleteAssetCategory: (tenantId: string, id: string) =>
		api.requestModule<void>('DELETE', `${base(tenantId)}/asset-categories/${encodeURIComponent(id)}`),
	// --- expenses ---
	listExpenses: (tenantId: string, filter?: ExpenseFilter) => {
		const params = new URLSearchParams();
		if (filter?.status) params.set('status', filter.status);
		if (filter?.limit) params.set('limit', String(filter.limit));
		const qs = params.toString();
		return api.requestModule<Expense[]>('GET', `${base(tenantId)}/expenses${qs ? '?' + qs : ''}`);
	},
	getExpense: (tenantId: string, id: string) =>
		api.requestModule<Expense>('GET', `${base(tenantId)}/expenses/${encodeURIComponent(id)}`),
	createExpense: (tenantId: string, input: CreateExpenseInput) =>
		api.requestModule<Expense>('POST', `${base(tenantId)}/expenses`, input),
	submitExpense: (tenantId: string, id: string) =>
		api.requestModule<Expense>('POST', `${base(tenantId)}/expenses/${encodeURIComponent(id)}/submit`, {}),
	approveExpense: (tenantId: string, id: string) =>
		api.requestModule<Expense>('POST', `${base(tenantId)}/expenses/${encodeURIComponent(id)}/approve`, {}),
	rejectExpense: (tenantId: string, id: string, reason: string) =>
		api.requestModule<Expense>('POST', `${base(tenantId)}/expenses/${encodeURIComponent(id)}/reject`, { reason }),
	postExpense: (tenantId: string, id: string) =>
		api.requestModule<Expense>('POST', `${base(tenantId)}/expenses/${encodeURIComponent(id)}/post`, {}),
	listExpenseReceipts: (tenantId: string, id: string) =>
		api.requestModule<ExpenseReceipt[]>('GET', `${base(tenantId)}/expenses/${encodeURIComponent(id)}/receipts`),
	attachExpenseReceipt: (tenantId: string, id: string, documentId: string) =>
		api.requestModule<ExpenseReceipt>('POST', `${base(tenantId)}/expenses/${encodeURIComponent(id)}/receipts`, { document_id: documentId }),
	detachExpenseReceipt: (tenantId: string, id: string, documentId: string) =>
		api.requestModule<void>('DELETE', `${base(tenantId)}/expenses/${encodeURIComponent(id)}/receipts/${encodeURIComponent(documentId)}`),
	// --- recurring ---
	listRecurring: (tenantId: string, activeOnly = false) =>
		api.requestModule<RecurringInvoice[]>('GET', `${base(tenantId)}/recurring-invoices${activeOnly ? '?active_only=true' : ''}`),
	getRecurring: (tenantId: string, id: string) =>
		api.requestModule<RecurringInvoice>('GET', `${base(tenantId)}/recurring-invoices/${encodeURIComponent(id)}`),
	pauseRecurring: (tenantId: string, id: string) =>
		api.requestModule<void>('POST', `${base(tenantId)}/recurring-invoices/${encodeURIComponent(id)}/pause`, {}),
	resumeRecurring: (tenantId: string, id: string) =>
		api.requestModule<void>('POST', `${base(tenantId)}/recurring-invoices/${encodeURIComponent(id)}/resume`, {}),
	generateRecurring: (tenantId: string, id: string) =>
		api.requestModule<RecurringGenerationResult>('POST', `${base(tenantId)}/recurring-invoices/${encodeURIComponent(id)}/generate`, {}),
};

// --- assets types ---

export type AssetStatus = 'DRAFT' | 'ACTIVE' | 'DISPOSED' | 'SOLD';
export type DepreciationMethod = 'STRAIGHT_LINE' | 'DECLINING_BALANCE' | 'UNITS_OF_PRODUCTION';
export type DisposalMethod = 'SOLD' | 'SCRAPPED' | 'DONATED' | 'LOST';

export interface AssetCategory {
	id: string;
	tenant_id: string;
	name: string;
	description?: string;
	depreciation_method: DepreciationMethod;
	default_useful_life_months: number;
	default_residual_value_percent: Decimal;
	asset_account_id?: string;
	depreciation_expense_account_id?: string;
	accumulated_depreciation_account_id?: string;
	created_at: string;
	updated_at: string;
}

export interface FixedAsset {
	id: string;
	tenant_id: string;
	asset_number: string;
	name: string;
	description?: string;
	category_id?: string;
	status: AssetStatus;
	purchase_date: string;
	purchase_cost: Decimal;
	serial_number?: string;
	location?: string;
	depreciation_method: DepreciationMethod;
	useful_life_months: number;
	residual_value: Decimal;
	accumulated_depreciation: Decimal;
	book_value: Decimal;
	last_depreciation_date?: string;
	disposal_date?: string;
	disposal_method?: DisposalMethod;
	disposal_proceeds: Decimal;
	asset_account_id?: string;
	depreciation_expense_account_id?: string;
	accumulated_depreciation_account_id?: string;
	created_at: string;
	updated_at: string;
}

export interface DepreciationEntry {
	id: string;
	tenant_id: string;
	asset_id: string;
	depreciation_date: string;
	period_start: string;
	period_end: string;
	depreciation_amount: Decimal;
	accumulated_total: Decimal;
	book_value_after: Decimal;
	notes?: string;
	created_at: string;
}

export interface CreateAssetInput {
	name: string;
	description?: string;
	category_id?: string;
	purchase_date: string;
	purchase_cost: string;
	useful_life_months?: number;
	depreciation_method?: DepreciationMethod;
	residual_value?: string;
	serial_number?: string;
	location?: string;
	asset_account_id?: string;
	depreciation_expense_account_id?: string;
	accumulated_depreciation_account_id?: string;
}

export interface DisposeAssetInput {
	disposal_date: string;
	disposal_method: DisposalMethod;
	disposal_proceeds?: string;
	disposal_proceeds_account_id?: string;
	disposal_gain_loss_account_id?: string;
	disposal_notes?: string;
}

export interface RecordDepreciationInput {
	period_start: string;
	period_end: string;
	notes?: string;
	depreciation_expense_account_id?: string;
	accumulated_depreciation_account_id?: string;
}

export interface CreateAssetCategoryInput {
	name: string;
	description?: string;
	depreciation_method?: DepreciationMethod;
	default_useful_life_months?: number;
	default_residual_value_percent?: string;
	asset_account_id?: string;
	depreciation_expense_account_id?: string;
	accumulated_depreciation_account_id?: string;
}
