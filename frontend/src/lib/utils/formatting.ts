import Decimal from 'decimal.js';

/** Shared formatting helpers. */

/** Display defaults: the books are Canadian (CAD only; foreign currency is not supported). */
export const DEFAULT_LOCALE = 'en-CA';
export const DEFAULT_CURRENCY = 'CAD';

export interface FormatCurrencyOptions {
	locale?: string;
	currency?: string;
	minimumFractionDigits?: number;
	maximumFractionDigits?: number;
}

export function formStringValue(value: string | number): string {
	return String(value).trim();
}

export function optionalFormStringValue(value: string | number): string | undefined {
	const text = formStringValue(value);
	return text === '' ? undefined : text;
}

/**
 * Format a value as currency using Intl.NumberFormat.
 * Handles Decimal.js instances, numbers, and string values.
 *
 * @param value - The value to format (Decimal, number, or string)
 * @param options - Formatting options (locale, currency)
 * @returns Formatted currency string
 */
export function formatCurrency(
	value: Decimal | number | string,
	options: FormatCurrencyOptions = {}
): string {
	const {
		locale = DEFAULT_LOCALE,
		currency = DEFAULT_CURRENCY,
		minimumFractionDigits,
		maximumFractionDigits
	} = options;

	// Intl accepts numeric strings directly, preserving cents above the safe integer range.
	const amount = typeof value === 'number' ? value : value.toString() as Intl.StringNumericLiteral;

	return new Intl.NumberFormat(locale, {
		style: 'currency',
		currency,
		minimumFractionDigits,
		maximumFractionDigits
	}).format(amount);
}

/**
 * Format a date string for display.
 *
 * @param dateStr - ISO date string
 * @param locale - Locale for formatting (default: 'en-CA')
 * @returns Formatted date string
 */
export function formatDate(dateStr: string, locale: string = DEFAULT_LOCALE): string {
	return new Date(dateStr).toLocaleDateString(locale, calendarDateZone(dateStr));
}

const DATE_ONLY = /^\d{4}-\d{2}-\d{2}$/;
const MIDNIGHT_UTC = /^\d{4}-\d{2}-\d{2}T00:00:00(\.0+)?Z$/;

/**
 * A date-only string ("2026-05-20") is a calendar day, not a moment. JavaScript parses it as
 * UTC midnight, so formatting it in a timezone west of UTC (Ontario) shows the previous day.
 * The API returns date fields the same way, as "2026-05-20T00:00:00Z". Both forms are
 * therefore formatted in UTC; any other timestamp uses the viewer's timezone.
 */
export function calendarDateZone(dateStr: string): { timeZone?: string } {
	return DATE_ONLY.test(dateStr) || MIDNIGHT_UTC.test(dateStr) ? { timeZone: 'UTC' } : {};
}
