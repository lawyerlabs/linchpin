import { describe, it, expect, beforeEach } from 'vitest';
import * as m from '#lib/paraglide/messages.js';
import { setLocale, getLocale, locales, baseLocale } from '#lib/paraglide/runtime.js';

describe('i18n Messages', () => {
	beforeEach(() => {
		// Reset to base locale before each test
		setLocale(baseLocale, { reload: false });
	});

	describe('Locale Configuration', () => {
		it('should have English as base locale', () => {
			expect(baseLocale).toBe('en');
		});

		it('should support only the English locale', () => {
			expect(locales).toEqual(['en']);
		});

		it('should default to English locale', () => {
			expect(getLocale()).toBe('en');
		});
	});

	describe('Common Messages', () => {
		it('should have save message in English', () => {
			setLocale('en', { reload: false });
			expect(m.common_save()).toBe('Save');
		});

		it('should have cancel message', () => {
			setLocale('en', { reload: false });
			expect(m.common_cancel()).toBe('Cancel');
		});

		it('should have delete message', () => {
			setLocale('en', { reload: false });
			expect(m.common_delete()).toBe('Delete');
		});

		it('should have loading message', () => {
			setLocale('en', { reload: false });
			expect(m.common_loading()).toBe('Loading...');
		});
	});

	describe('Navigation Messages', () => {
		it('should have dashboard', () => {
			setLocale('en', { reload: false });
			expect(m.nav_dashboard()).toBe('Dashboard');
		});

		it('should have contacts', () => {
			setLocale('en', { reload: false });
			expect(m.nav_contacts()).toBe('Contacts');
		});

		it('should have settings', () => {
			setLocale('en', { reload: false });
			expect(m.nav_settings()).toBe('Settings');
		});
	});

	describe('Authentication Messages', () => {
		it('should have login', () => {
			setLocale('en', { reload: false });
			expect(m.auth_login()).toBe('Sign In');
		});

		it('should have welcome back', () => {
			setLocale('en', { reload: false });
			expect(m.auth_welcomeBack()).toBe('Welcome Back');
		});
	});

	describe('Onboarding Messages', () => {
		it('should have welcome message', () => {
			setLocale('en', { reload: false });
			expect(m.onboarding_welcome()).toBe('Welcome to Linchpin');
		});

		it('should have step titles', () => {
			setLocale('en', { reload: false });
			expect(m.onboarding_step1Title()).toBe('Company');
			expect(m.onboarding_step2Title()).toBe('Branding');
			expect(m.onboarding_step3Title()).toBe('Contact');
			expect(m.onboarding_step4Title()).toBe('Done');
		});

		it('should have navigation buttons', () => {
			setLocale('en', { reload: false });
			expect(m.onboarding_continue()).toBe('Continue');
			expect(m.onboarding_back()).toBe('Back');
			expect(m.onboarding_skip()).toBe('Skip Setup');
		});
	});

	describe('Error Messages', () => {
		it('should have error messages', () => {
			setLocale('en', { reload: false });
			expect(m.errors_loadFailed()).toBe('Failed to load data');
			expect(m.errors_saveFailed()).toBe('Failed to save changes');
		});
	});

	describe('Parameterized Messages', () => {
		it('should handle parameterized messages correctly', () => {
			setLocale('en', { reload: false });
			const result = m.bankingImport_importedTransactions({ count: '5' });
			expect(result).toContain('5');
		});
	});
});

describe('i18n Message Completeness', () => {
	it('should have all required common messages', () => {
		const requiredMessages = [
			'common_save',
			'common_cancel',
			'common_delete',
			'common_edit',
			'common_create',
			'common_loading',
			'common_search',
			'common_actions',
			'common_status',
			'common_date',
			'common_amount',
			'common_name',
			'common_email',
			'common_phone',
			'common_address'
		];

		for (const msgKey of requiredMessages) {
			expect(m).toHaveProperty(msgKey);
			expect(typeof (m as unknown as Record<string, () => string>)[msgKey]).toBe('function');
		}
	});

	it('should have all required navigation messages', () => {
		const requiredMessages = [
			'nav_dashboard',
			'nav_contacts',
			'nav_settings',
			'nav_logout'
		];

		for (const msgKey of requiredMessages) {
			expect(m).toHaveProperty(msgKey);
			expect(typeof (m as unknown as Record<string, () => string>)[msgKey]).toBe('function');
		}
	});

	it('should have all required onboarding messages', () => {
		const requiredMessages = [
			'onboarding_welcome',
			'onboarding_subtitle',
			'onboarding_step1Title',
			'onboarding_step2Title',
			'onboarding_step3Title',
			'onboarding_step4Title',
			'onboarding_companyInfo',
			'onboarding_companyName',
			'onboarding_continue',
			'onboarding_back',
			'onboarding_skip',
			'onboarding_goToDashboard'
		];

		for (const msgKey of requiredMessages) {
			expect(m).toHaveProperty(msgKey);
			expect(typeof (m as unknown as Record<string, () => string>)[msgKey]).toBe('function');
		}
	});
});
