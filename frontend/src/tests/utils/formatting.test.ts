import { describe, it, expect } from 'vitest';
import Decimal from 'decimal.js';
import {
	formStringValue,
	optionalFormStringValue,
	formatCurrency,
	formatDate,
	calendarDateZone,
	DEFAULT_CURRENCY,
	DEFAULT_LOCALE
} from '#lib/utils/formatting.ts';

describe('Formatting Utilities', () => {
	describe('form string helpers', () => {
		it('trims string and number form values', () => {
			expect(formStringValue('  INV-1  ')).toBe('INV-1');
			expect(formStringValue(42)).toBe('42');
		});

		it('returns undefined for blank optional form values', () => {
			expect(optionalFormStringValue('  ')).toBeUndefined();
			expect(optionalFormStringValue('  ACME  ')).toBe('ACME');
			expect(optionalFormStringValue(0)).toBe('0');
		});
	});

	describe('formatCurrency', () => {
		it('formats number values correctly', () => {
			const result = formatCurrency(100);
			expect(result).toContain('100');
			expect(result).toContain('$');
		});

		it('formats string values correctly', () => {
			const result = formatCurrency('250.50');
			expect(result).toContain('250');
		});

		it('formats Decimal values correctly', () => {
			const decimal = new Decimal('1234.56');
			const result = formatCurrency(decimal);
			expect(result).toContain('1');
			expect(result).toContain('234');
		});

		it('preserves cents in large ledger balances', () => {
			expect(formatCurrency(new Decimal('9007199254740992.01'))).toBe('$9,007,199,254,740,992.01');
		});

		it('uses custom locale when provided', () => {
			const result = formatCurrency(1000, { locale: 'en-US', currency: 'USD' });
			expect(result).toContain('$');
			expect(result).toContain('1,000');
		});

		it('defaults to Canadian locale and CAD', () => {
			expect(formatCurrency(1234.5)).toBe('$1,234.50');
			expect(DEFAULT_LOCALE).toBe('en-CA');
			expect(DEFAULT_CURRENCY).toBe('CAD');
		});

		it('honours fraction digit options', () => {
			expect(formatCurrency(1234.5, { maximumFractionDigits: 0 })).toBe('$1,235');
		});

		it('handles zero correctly', () => {
			const result = formatCurrency(0);
			expect(result).toContain('0');
		});

		it('handles negative values correctly', () => {
			const result = formatCurrency(-100);
			expect(result).toContain('100');
		});
	});

	describe('formatDate', () => {
		it('formats date string correctly with default locale', () => {
			const result = formatDate('2024-06-15');
			expect(result).toContain('15');
			expect(result).toContain('2024');
		});

		it('uses custom locale when provided', () => {
			const result = formatDate('2024-06-15', 'en-US');
			expect(result).toContain('2024');
		});

		it('handles different date formats', () => {
			const result = formatDate('2024-01-01');
			expect(result).toContain('1');
			expect(result).toContain('2024');
		});

		it('handles end of year dates', () => {
			const result = formatDate('2024-12-31');
			expect(result).toContain('31');
			expect(result).toContain('12');
			expect(result).toContain('2024');
		});

		it('shows a date-only string as the same calendar day in any timezone', () => {
			expect(formatDate('2024-06-15')).toBe('2024-06-15');
			expect(formatDate('2024-01-01')).toBe('2024-01-01');
		});

		it('shows the API date form (midnight UTC) as the same calendar day in any timezone', () => {
			expect(formatDate('2024-06-15T00:00:00Z')).toBe('2024-06-15');
			expect(formatDate('2024-06-15T00:00:00.000Z')).toBe('2024-06-15');
		});
	});

	describe('calendarDateZone', () => {
		it('uses UTC for calendar dates and the viewer zone for real timestamps', () => {
			expect(calendarDateZone('2024-06-15')).toEqual({ timeZone: 'UTC' });
			expect(calendarDateZone('2024-06-15T00:00:00Z')).toEqual({ timeZone: 'UTC' });
			expect(calendarDateZone('2024-06-15T03:00:00Z')).toEqual({});
		});
	});
});
