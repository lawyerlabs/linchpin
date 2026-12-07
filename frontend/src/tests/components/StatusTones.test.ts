import { describe, expect, it } from 'vitest';
import {
	emailDeliveryTone,
	emailConfigTone,
	runTone,
	stageTone,
	starterTone
} from '#lib/components/statusTones.ts';

describe('statusTones – state→tone mapping', () => {
	describe('emailDeliveryTone', () => {
		it('SENT → success', () => expect(emailDeliveryTone.SENT).toBe('success'));
		it('PENDING → pending', () => expect(emailDeliveryTone.PENDING).toBe('pending'));
		it('FAILED → destructive', () => expect(emailDeliveryTone.FAILED).toBe('destructive'));
	});

	describe('emailConfigTone', () => {
		it('configured → success', () => expect(emailConfigTone(true)).toBe('success'));
		it('not configured → warning', () => expect(emailConfigTone(false)).toBe('warning'));
	});

	describe('runTone (handoff run_status)', () => {
		it('queued → pending', () => expect(runTone.queued).toBe('pending'));
		it('claimed → info', () => expect(runTone.claimed).toBe('info'));
		it('finished → success', () => expect(runTone.finished).toBe('success'));
		it('failed → destructive', () => expect(runTone.failed).toBe('destructive'));
		it('cancelled → secondary', () => expect(runTone.cancelled).toBe('secondary'));
	});

	describe('stageTone (workflow stage/column)', () => {
		it('completed → success', () => expect(stageTone(true)).toBe('success'));
		it('not completed → secondary', () => expect(stageTone(false)).toBe('secondary'));
		it('undefined → secondary', () => expect(stageTone(undefined)).toBe('secondary'));
	});

	describe('starterTone (onboarding template)', () => {
		it('reviewed → success', () => expect(starterTone(true)).toBe('success'));
		it('draft (not reviewed) → warning', () => expect(starterTone(false)).toBe('warning'));
	});
});
