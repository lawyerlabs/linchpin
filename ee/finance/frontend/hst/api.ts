import { api } from '#lib/api.ts';
import { financeBase } from '../api.ts';

type Amount = string | { toString(): string };

export interface Adjustment {
	line: string;
	amount: string;
	reason: string;
	evidence_reference: string;
}

export interface Disposition {
	journal_entry_id: string;
	source_digest: string;
	reason: string;
	evidence_reference: string;
}

export interface PrepareWorkpaper {
	period_start: string;
	period_end: string;
	method: 'regular';
	adjustments: Adjustment[];
	non_tax_reviews?: Disposition[];
	settlement_reviews?: Disposition[];
}

export interface WorkpaperSummary {
	id: string;
	period_start: string;
	period_end: string;
	version: number;
	status: 'draft' | 'approved';
	method: string;
	prepared_by: string;
	prepared_at: string;
	reviewed_at?: string;
	review_note?: string;
}

export interface WorkpaperSource {
	journal_entry_id: string;
	journal_line_id: string;
	entry_number: string;
	entry_date: string;
	source_type: string;
	source_id: string;
	account_code: string;
	tax_code: string;
	currency: string;
	debit: Amount;
	credit: Amount;
	return_line?: string;
	contribution: Amount;
	non_tax_review_digest?: string;
	settlement_review_digest?: string;
}

export interface Workpaper extends WorkpaperSummary {
	lines: Record<string, Amount>;
	sources: WorkpaperSource[];
	flags: string[];
	flagged_invoice_ids?: string[];
	adjustments: (Omit<Adjustment, 'amount'> & { amount: Amount })[];
	non_tax_reviews?: Disposition[];
	settlement_reviews?: Disposition[];
}

function workpapers(firm: string, id?: string) {
	const base = `${financeBase(firm)}/tax/hst/workpapers`;
	return id ? `${base}/${encodeURIComponent(id)}` : base;
}

export const hstApi = {
	actor: () => api.getCurrentUser(),
	list: (firm: string) => api.requestModule<WorkpaperSummary[]>('GET', workpapers(firm)),
	get: (firm: string, id: string) => api.requestModule<Workpaper>('GET', workpapers(firm, id)),
	prepare: (firm: string, input: PrepareWorkpaper) =>
		api.requestModule<Workpaper>('POST', workpapers(firm), input),
	approve: (firm: string, id: string, note: string) =>
		api.requestModule<Workpaper>('POST', `${workpapers(firm, id)}/approve`, { note }),
	export: (firm: string, id: string) => api.fetchModuleFile(`${workpapers(firm, id)}/export`)
};
