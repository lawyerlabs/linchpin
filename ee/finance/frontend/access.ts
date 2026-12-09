import type { Decimal as DecimalType } from 'decimal.js';
import Decimal from 'decimal.js';

// Fail closed: an unknown role (not yet loaded) can't write. The server checks every write anyway.
const writeRoles = new Set(['owner', 'admin', 'accountant']);
export function canWriteFinance(role: string | null, writable: ReadonlySet<string>): boolean {
	return writable.has('finance') && role !== null && writeRoles.has(role);
}

// Ledger-final actions (post, void, approve, complete, close) need approve_entries: owner and admin.
const approveRoles = new Set(['owner', 'admin']);
export function canApproveFinance(role: string | null, writable: ReadonlySet<string>): boolean {
	return writable.has('finance') && role !== null && approveRoles.has(role);
}
export const approvalNeeded = 'Only an owner or admin can post, void, approve or complete. Ask one to finish this step.';

// Parses a user-entered amount. Empty means zero; anything else must be a finite, non-negative number.
export function parseAmount(value: string): DecimalType | null {
	const v = value.trim();
	if (v === '') return new Decimal(0);
	if (!/^\d+(\.\d+)?$/.test(v)) return null;
	return new Decimal(v);
}

// Reporting groups need an owner of every member firm (ADR-014); the server checks each firm live.
export function canManageGroups(role: string | null, writable: ReadonlySet<string>): boolean {
	return writable.has('finance') && role === 'owner';
}
