import { describe, expect, it } from 'vitest';
import { buildNavigation, navigationLinks } from '#lib/components/shell/nav.ts';

describe('navigation (ADR-009)', () => {
	it('lists practice links, module pages and Settings in a fixed order', () => {
		const nav = buildNavigation([], () => 'Engagements');

		expect(nav.practice.map((link) => [link.href, link.label()])).toEqual([
			['/dashboard', 'Today'],
			['/matters', 'Engagements'],
			['/boards', 'Workflows'],
			['/contacts', 'Contacts'],
			['/files', 'Files']
		]);
		expect(nav.plugins).toBeNull();
		expect(nav.settings.items.map((item) => item.href)).toEqual(['/settings']);
		expect(navigationLinks(nav).some((link) => link.href === '/boards/deadlines')).toBe(false);
	});

	it('shows plugin administration to instance operators', () => {
		const nav = buildNavigation([], () => 'Matters', [], true);
		expect(nav.settings.items.map((item) => item.href)).toEqual(['/settings', '/admin/plugins']);
	});

	it('keeps practice and settings destinations without any Finance routes', () => {
		const nav = buildNavigation([], () => 'Matters');
		const destinations = navigationLinks(nav).map((link) => link.href);
		expect(destinations).toEqual(expect.arrayContaining(['/dashboard', '/matters', '/contacts', '/boards', '/files', '/settings']));
		for (const href of ['/invoices', '/payments', '/reports', '/documents', '/migration', '/journal']) {
			expect(destinations).not.toContain(href);
		}
	});

	it('includes enabled module pages in the rail and workspace search', () => {
		const entry = { path: '/modules/sample', label: 'Sample records' };
		const nav = buildNavigation([], () => 'Matters', [{ id: 'sample', navigation: [entry] }]);
		expect(nav.addons[0].items[0].label()).toBe(entry.label);
		expect(navigationLinks(nav).map(link => link.href)).toContain(entry.path);
	});

	it('puts plugin pages between module pages and Settings', () => {
		const nav = buildNavigation([{ path: '/plugins/time', label: 'Time', pluginId: 'p-1', pluginName: 'Time' }], () => 'Matters');
		const hrefs = navigationLinks(nav).map((link) => link.href);

		expect(nav.plugins?.items.map((item) => item.label())).toEqual(['Time']);
		expect(hrefs.indexOf('/plugins/time')).toBeGreaterThan(hrefs.indexOf('/files'));
		expect(hrefs.indexOf('/plugins/time')).toBeLessThan(hrefs.indexOf('/settings'));
	});

	it('includes calendar in practice links immediately after workflows when calendar module entitlement is present, without duplicate addon group', () => {
		const nav = buildNavigation([], () => 'Matters', [{ id: 'calendar', navigation: null }, { id: 'other', navigation: [{ path: '/modules/other', label: 'Other' }] }]);
		const practiceHrefs = nav.practice.map(link => link.href);
		expect(practiceHrefs).toEqual(['/dashboard', '/matters', '/boards', '/calendar', '/contacts', '/files']);
		expect(nav.addons.map(g => g.id)).toEqual(['other']);
		expect(navigationLinks(nav).filter(l => l.href === '/calendar')).toHaveLength(1);
	});

	it('omits calendar from practice links and search when calendar module entitlement is absent', () => {
		const nav = buildNavigation([], () => 'Matters', [{ id: 'other', navigation: [{ path: '/modules/other', label: 'Other' }] }]);
		const practiceHrefs = nav.practice.map(link => link.href);
		expect(practiceHrefs).not.toContain('/calendar');
		expect(navigationLinks(nav).map(l => l.href)).not.toContain('/calendar');
	});
});
