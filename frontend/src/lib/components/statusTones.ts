import type { BadgeVariant } from '#lib/components/ui/badge/index.ts';
import type { EmailStatus, MatterTask } from '#lib/api.ts';

/** Domain state → Badge tone. Labels stay at call sites (paraglide). */
export const emailDeliveryTone: Record<EmailStatus, BadgeVariant> = {
	PENDING: 'pending',
	SENT: 'success',
	FAILED: 'destructive'
};

export const runTone: Record<NonNullable<MatterTask['run_status']>, BadgeVariant> = {
	queued: 'pending',
	claimed: 'info',
	finished: 'success',
	failed: 'destructive',
	cancelled: 'secondary'
};

/** Workflow column/stage: done columns are success, others secondary. */
export const stageTone = (completed?: boolean): BadgeVariant => (completed ? 'success' : 'secondary');

/** Email setup: configured is success, otherwise needs attention. */
export const emailConfigTone = (configured: boolean): BadgeVariant => (configured ? 'success' : 'warning');

/** Starter templates: unreviewed ones are drafts. */
export const starterTone = (reviewed: boolean): BadgeVariant => (reviewed ? 'success' : 'warning');
