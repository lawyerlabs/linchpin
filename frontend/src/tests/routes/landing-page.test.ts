import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen, within } from '@testing-library/svelte';
const publicEnv = vi.hoisted(() => ({
  PUBLIC_API_URL: 'http://localhost:8080' as string | undefined,
  PUBLIC_DEMO_MODE: undefined as string | undefined
}));
vi.mock('$app/env/public', () => publicEnv);
import { baseLocale, setLocale } from '#lib/paraglide/runtime.js';
import Page from '../../routes/+page.svelte';
import LoginPage from '../../routes/login/+page.svelte';


describe('landing page', () => {
	beforeEach(() => {
		setLocale(baseLocale, { reload: false });
	});

	afterEach(() => {
		cleanup();
	});

	it('leads with the approved hero and the free download CTA', () => {
		const { container } = render(Page);

		expect(screen.getByRole('heading', { level: 1, name: 'Stop renting your filing cabinet.' })).toBeInTheDocument();
		const primary = screen.getAllByRole('link', { name: 'Download free' })[0];
		expect(primary).toHaveAttribute('href', 'https://github.com/lawyerlabs/linchpin');
		expect(primary).not.toHaveAttribute('target');
		const hero = container.querySelector('.hero img');
		expect(hero).toHaveAttribute('src', '/showcase/hero-filing-cabinet.webp');
		expect(hero?.getAttribute('alt')).toMatch(/filing cabinet/);
	});

	it('offers the secondary /login link and a final demo CTA', () => {
		render(Page);

		const sign = screen.getAllByRole('link', { name: 'Sign in' });
		expect(sign.some((link) => link.getAttribute('href') === '/login')).toBe(true);

		for (const demo of screen.getAllByRole('link', { name: 'Try working demo' })) {
			expect(demo).toHaveAttribute('href', 'https://linchpin.lawyerxlabs.com/login');
		}
	});

	it('states that practice management is free and extra features are paid', () => {
		const { container } = render(Page);

		const plans = container.querySelector('#pricing') as HTMLElement;
		expect(within(plans).getByRole('heading', { name: 'Practice management is free. Pay only for what you add.' })).toBeInTheDocument();
		expect(within(plans).getByRole('heading', { name: 'Free' })).toBeInTheDocument();
		expect(within(plans).getByRole('heading', { name: 'Paid modules' })).toBeInTheDocument();
		expect(within(plans).getByRole('heading', { name: 'Want something else? Build it.' })).toBeInTheDocument();
	});

	it('renders the five showcase sections in the approved order', () => {
		const { container } = render(Page);

		const ids = Array.from(container.querySelectorAll('section.showcase')).map((s) => s.id);
		expect(ids).toEqual(['matters', 'workflow', 'reviews', 'search', 'documents']);
	});

	it('renders five real 1440x900 screenshots with alt text and lazy loading', () => {
		const { container } = render(Page);

		const images = Array.from(container.querySelectorAll<HTMLImageElement>('section.showcase img'));
		expect(images).toHaveLength(5);
		for (const img of images) {
			expect(img.getAttribute('src')).toMatch(/^\/showcase\/[a-z-]+\.webp$/);
			expect(img.getAttribute('width')).toBe('1440');
			expect(img.getAttribute('height')).toBe('900');
			expect(img.getAttribute('alt')?.length ?? 0).toBeGreaterThan(20);
			expect(img.getAttribute('loading')).toBe('lazy');
		}
		expect(new Set(images.map((img) => img.getAttribute('src'))).size).toBe(5);
	});

	it('offers phone sources only for matters and task review below 768px', () => {
		const { container } = render(Page);

		const sources = Array.from(container.querySelectorAll<HTMLSourceElement>('section.showcase picture source'));
		expect(sources).toHaveLength(2);
		expect(sources.map((source) => source.getAttribute('srcset'))).toEqual([
			'/showcase/matter-workspace-mobile.webp',
			'/showcase/task-review-mobile.webp'
		]);
		for (const source of sources) {
			expect(source.getAttribute('media')).toBe('(max-width: 767px)');
			expect(source.getAttribute('width')).toBe('390');
			expect(source.getAttribute('height')).toBe('844');
		}
	});

	it('does not render a waitlist, prices, or fabricated preview', () => {
		const { container } = render(Page);

		expect(container.querySelector('form')).toBeNull();
		expect(container.querySelector('input')).toBeNull();
		expect(container.querySelector('.dashboard-preview')).toBeNull();
		expect(screen.queryByText(/waitlist/i)).toBeNull();
		expect(screen.queryByText(/CA\$/)).toBeNull();
	});

	it('states the sample-data disclosure and the ownership responsibilities', () => {
		render(Page);

		expect(screen.getByText(/differs from the public demo data/i)).toBeInTheDocument();
		expect(screen.getByText(/Your firm handles backups and updates/)).toBeInTheDocument();
		expect(screen.getByText(/not been signed off for live client or trust records/)).toBeInTheDocument();
		expect(screen.queryByText(/help you deploy/i)).toBeNull();
	});
});

describe('login page demo notice', () => {
	const DEMO_NOTICE = /Public demo login: email demo1@example.com, password demo12345/;
	let previousDemoMode: string | undefined;

	beforeEach(() => {
		setLocale(baseLocale, { reload: false });
		previousDemoMode = publicEnv.PUBLIC_DEMO_MODE;
	});

	afterEach(() => {
		publicEnv.PUBLIC_DEMO_MODE = previousDemoMode;
		cleanup();
	});

	it('shows the public demo notice only when PUBLIC_DEMO_MODE is true', () => {
		publicEnv.PUBLIC_DEMO_MODE = 'true';
		render(LoginPage);
		expect(screen.getByText(DEMO_NOTICE)).toBeInTheDocument();
	});

	it('hides the demo notice when PUBLIC_DEMO_MODE is unset', () => {
		publicEnv.PUBLIC_DEMO_MODE = undefined;
		render(LoginPage);
		expect(screen.queryByText(/Public demo login/)).toBeNull();
	});

	it('hides the demo notice when PUBLIC_DEMO_MODE is false', () => {
		publicEnv.PUBLIC_DEMO_MODE = 'false';
		render(LoginPage);
		expect(screen.queryByText(/Public demo login/)).toBeNull();
	});

	it('keeps the login inputs blank even when the demo notice is shown', () => {
		publicEnv.PUBLIC_DEMO_MODE = 'true';
		render(LoginPage);
		expect(screen.getByText(DEMO_NOTICE)).toBeInTheDocument();
		expect((document.querySelector('#email') as HTMLInputElement).value).toBe('');
		expect((document.querySelector('#password') as HTMLInputElement).value).toBe('');
	});
});
