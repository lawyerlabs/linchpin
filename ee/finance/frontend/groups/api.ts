// Reporting group API client (ADR-014). Routes sit under any firm the caller can open; the host
// checks ownership of every member firm and answers a refusal with one 403 that names no firm.
import * as m from '#lib/paraglide/messages.js';
import { api } from '#lib/api.ts';
import { HttpError } from '#lib/errors.ts';
import { parseApiError } from '#lib/utils/tenant.ts';
import { financeBase } from '../api.ts';

type Amount = string | { toString(): string };

export interface GroupFirm { tenant_id: string; base_currency: string }
export interface Group { id: string; name: string; reporting_currency: string; firms: GroupFirm[] }

// The Go config structs carry no JSON tags, so field names are the Go names.
export interface AccountMap { TenantID: string; AccountID: string; GroupCode: string }
export interface ContactMap { TenantID: string; ContactID: string; CounterpartyTenantID: string }
export interface IntercompanyAccount { TenantID: string; AccountID: string; Kind: string }
export interface TranslationRate { FromCurrency: string; ToCurrency: string; RateType: string; RateDate: string; Rate: Amount; Source: string }
export interface ConsolidationConfig {
	unsupported_structure: boolean;
	unsupported_structure_reason: string;
	account_maps: AccountMap[] | null;
	contact_maps: ContactMap[] | null;
	intercompany_accounts: IntercompanyAccount[] | null;
	rates: TranslationRate[] | null;
}

export type ConsolidatedSlug = 'consolidated-trial-balance' | 'consolidated-balance-sheet' | 'consolidated-income-statement';

export interface StatementRow {
	section?: string;
	kind: string;
	code: string;
	name: string;
	type?: string;
	source: Record<string, Amount>;
	translated: Record<string, Amount | null>;
	elimination: Amount;
	adjustment: Amount;
	consolidated: Amount | null;
}
export interface ConsolidatedReport {
	group_id: string;
	report: ConsolidatedSlug;
	start_date: string;
	end_date: string;
	reporting_currency: string;
	status: 'consolidated' | 'draft';
	firms: { tenant_id: string; name: string; base_currency: string; source_reports: string[] }[];
	issues: { kind: string; firm_id?: string; detail: string }[] | null;
	rates: { firm_id: string; from_currency: string; to_currency: string; rate_type: string; rate_date: string; rate: Amount | null; source?: string; rate_id?: string; status: string }[] | null;
	intercompany_pairs: { mapping: string; firm_a: string; account_a: string; amount_a: Amount | null; firm_b?: string; account_b?: string; amount_b: Amount | null; difference: Amount | null; status: string }[] | null;
	eliminations: { firm_id: string; account_id: string; code: string; type: string; counterparty_firm_id: string; amount: Amount; mapping: string }[] | null;
	adjustments: { id: string; debit: Amount; credit: Amount; status: string }[] | null;
	statement: Record<string, StatementRow | StatementRow[] | Amount | boolean | null>;
}

const groups = (tenantId: string) => `${financeBase(tenantId)}/groups`;
const one = (tenantId: string, id: string) => `${groups(tenantId)}/${encodeURIComponent(id)}`;

export const groupsApi = {
	list: (tenantId: string) => api.requestModule<Group[] | null>('GET', groups(tenantId)),
	get: (tenantId: string, id: string) => api.requestModule<Group>('GET', one(tenantId, id)),
	create: (tenantId: string, input: { name: string; reporting_currency: string; firm_ids: string[] }) =>
		api.requestModule<Group>('POST', groups(tenantId), input),
	update: (tenantId: string, id: string, input: { name?: string; firm_ids?: string[] }) =>
		api.requestModule<Group>('PUT', one(tenantId, id), input),
	remove: (tenantId: string, id: string) => api.requestModule<void>('DELETE', one(tenantId, id)),
	consolidation: (tenantId: string, id: string) => api.requestModule<ConsolidationConfig>('GET', `${one(tenantId, id)}/consolidation`),
	saveConsolidation: (tenantId: string, id: string, config: ConsolidationConfig) =>
		api.requestModule<void>('PUT', `${one(tenantId, id)}/consolidation`, config),
	// The path without format; the page adds &format=json or a download format.
	reportPath: (tenantId: string, id: string, slug: ConsolidatedSlug, query: URLSearchParams) => `${one(tenantId, id)}/reports/${slug}?${query}`
};

// A refusal is one fixed message: it must not name a firm, a group or why it failed.
export function groupError(err: unknown): string {
	return err instanceof HttpError && err.status === 403 ? m.financeGroups_unavailable() : parseApiError(err);
}
