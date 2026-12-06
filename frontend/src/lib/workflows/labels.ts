import type { Tenant } from '#lib/api.ts';
import * as m from '#lib/paraglide/messages.js';

export function describeHandoff(value: unknown): string {
	if (value && typeof value === 'object' && 'handler_name' in value && typeof value.handler_name === 'string' && value.handler_name) {
		return m.handoff_to({ name: value.handler_name });
	}
	return m.handoff_title();
}

export interface MatterLabels {
	singular: string;
	plural: string;
}

function pluralizeWord(singular: string): string {
	const trimmed = singular.trim();
	if (!trimmed) return 'Matters';
	if (/[^aeiou]y$/i.test(trimmed)) {
		return `${trimmed.slice(0, -1)}ies`;
	}
	if (/(s|x|z|ch|sh)$/i.test(trimmed)) {
		return `${trimmed}es`;
	}
	return `${trimmed}s`;
}

/**
 * Resolves the tenant's configured label for "Matter" (ADR-004), defaulting to Matter / Matters.
 */
export function getMatterLabels(tenant?: Pick<Tenant, 'settings'> | null): MatterLabels {
	const configuredSingular = tenant?.settings?.matter_label?.trim();
	const configuredPlural = tenant?.settings?.matter_label_plural?.trim();

	const singular = configuredSingular || 'Matter';
	const plural = configuredPlural || (configuredSingular ? pluralizeWord(configuredSingular) : 'Matters');

	return { singular, plural };
}

/**
 * Returns today's YYYY-MM-DD calendar string in the tenant's configured timezone.
 */
export function todayInTimezone(timezone?: string | null, now: Date = new Date()): string {
	const zone = timezone?.trim() || 'UTC';
	try {
		return new Intl.DateTimeFormat('en-CA', {
			timeZone: zone,
			year: 'numeric',
			month: '2-digit',
			day: '2-digit'
		}).format(now);
	} catch {
		return new Intl.DateTimeFormat('en-CA', {
			timeZone: 'UTC',
			year: 'numeric',
			month: '2-digit',
			day: '2-digit'
		}).format(now);
	}
}
