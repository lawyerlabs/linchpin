import type { Decimal as DecimalType } from 'decimal.js';
import Decimal from 'decimal.js';

// Fail closed: an unknown role (not yet loaded) can't write. The server checks every write anyway.
const writeRoles = new Set(['owner', 'admin', 'accountant']);
export function canWriteFinance(role: string | null, writable: ReadonlySet<string>): boolean {
	return writable.has('finance') && role !== null && writeRoles.has(role);
}

// Parses a user-entered amount. Empty means zero; anything else must be a finite, non-negative number.
export function parseAmount(value: string): DecimalType | null {
	const v = value.trim();
	if (v === '') return new Decimal(0);
	if (!/^\d+(\.\d+)?$/.test(v)) return null;
	return new Decimal(v);
}
