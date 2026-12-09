<script lang="ts">
	import { Button } from "#lib/components/ui/button/index.js";
	import { browser } from '$app/env';
	import { api } from '#lib/api.ts';
	import * as m from '#lib/paraglide/messages.js';

	const LOGIN_URL = 'https://linchpin.lawyerxlabs.com/login';
	const REPO_URL = 'https://github.com/lawyerlabs/linchpin';

	// Captures in frontend/static/showcase/ are all 1440x900 (see manifest.json).
	type Shot = { src: string; alt: string; mobileSrc?: string };
	const shots: Record<'matter' | 'workflow' | 'review' | 'search' | 'documents', Shot> = {
		matter: { src: '/showcase/matter-workspace.webp', mobileSrc: '/showcase/matter-workspace-mobile.webp', alt: m.landing_matterAlt() },
		workflow: { src: '/showcase/workflow-board.webp', alt: m.landing_workflowAlt() },
		review: { src: '/showcase/task-review.webp', mobileSrc: '/showcase/task-review-mobile.webp', alt: m.landing_reviewAlt() },
		search: { src: '/showcase/workspace-search.webp', alt: m.landing_searchAlt() },
		documents: { src: '/showcase/document-review.webp', alt: m.landing_documentAlt() }
	};

	let isAuthenticated = $state(false);

	if (browser) {
		isAuthenticated = api.isAuthenticated;
	}
</script>

<svelte:head>
	<title>{m.landing_title()}</title>
	<meta name="description" content={m.landing_metaDescription()} />
	<meta property="og:title" content={m.landing_title()} />
	<meta property="og:description" content={m.landing_metaDescription()} />
	<meta property="og:type" content="website" />
	<meta property="og:image" content="https://lawyerxlabs.com/favicon-512.png" />
	<link rel="canonical" href="https://lawyerxlabs.com" />
</svelte:head>

{#snippet screenshot(shot: Shot)}
	<figure class="shot">
		<!-- svelte-ignore a11y_no_noninteractive_tabindex: focusable so keyboard users can scroll the overflow -->
		<div class="shot-scroll" class:shot-responsive={!!shot.mobileSrc} role="region" tabindex="0" aria-label={shot.alt}>
			{#if shot.mobileSrc}
				<picture>
					<source media="(max-width: 767px)" srcset={shot.mobileSrc} width="390" height="844" />
					<img src={shot.src} width="1440" height="900" alt={shot.alt} loading="lazy" />
				</picture>
			{:else}
				<img src={shot.src} width="1440" height="900" alt={shot.alt} loading="lazy" />
			{/if}
		</div>
	</figure>
{/snippet}

<div class="landing public-interface">
	<nav class="landing-nav">
		<div class="nav-container">
			<a href="/" class="brand">
				<img src="/brand/linchpin-logo.svg" alt="Linchpin" width="4757" height="1100" class="brand-logo" />
			</a>
			<div class="nav-links">
				{#if isAuthenticated}
					<Button href="/dashboard">{m.landing_goDashboard()}</Button>
				{:else}
					<Button variant="outline" href="/login">{m.landing_signIn()}</Button>
				{/if}
			</div>
		</div>
	</nav>

	<section class="hero">
		<div class="hero-content">
			<p class="eyebrow">{m.landing_heroEyebrow()}</p>
			<h1>{m.landing_heroTitle()}</h1>
			<p class="lede">{m.landing_heroSubtitle()}</p>
			<div class="cta-row">
				<Button size="lg" href={REPO_URL}>{m.landing_heroPrimaryCta()}</Button>
				<Button size="lg" variant="outline" href={LOGIN_URL}>{m.landing_heroSecondaryCta()}</Button>
			</div>
		</div>
		<img class="hero-image" src="/showcase/hero-filing-cabinet.webp" width="543" height="853" alt={m.landing_heroImageAlt()} fetchpriority="high" />
	</section>

	<section class="practice">
		<p class="eyebrow">{m.landing_practiceEyebrow()}</p>
		<h2>{m.landing_practiceTitle()}</h2>
		<p class="body">{m.landing_practiceBody()}</p>
	</section>

	<section class="plans" id="pricing">
		<p class="eyebrow">{m.landing_plansEyebrow()}</p>
		<h2>{m.landing_plansTitle()}</h2>
		<div class="plan-grid">
			<div class="plan">
				<h3>{m.landing_freeTitle()}</h3>
				<ul class="points">
					<li>{m.landing_freeMatters()}</li>
					<li>{m.landing_freeTasks()}</li>
					<li>{m.landing_freeFiles()}</li>
					<li>{m.landing_freeGuide()}</li>
				</ul>
			</div>
			<div class="plan">
				<h3>{m.landing_paidTitle()}</h3>
				<ul class="points">
					<li>{m.landing_paidAssistant()}</li>
					<li>{m.landing_paidMore()}</li>
				</ul>
				<p class="sample-note">{m.landing_paidContact()}</p>
			</div>
		</div>
		<h3 class="build-title">{m.landing_buildTitle()}</h3>
		<p class="body">{m.landing_buildBody()}</p>
	</section>

	<!-- Product showcase: five screenshot-led sections in order -->
	<section class="showcase" id="matters">
		<div class="showcase-row">
			<div class="showcase-text">
				<h2>{m.landing_matterTitle()}</h2>
				<p class="body">{m.landing_matterBody()}</p>
			</div>
			{@render screenshot(shots.matter)}
		</div>
	</section>

	<section class="showcase" id="workflow">
		<div class="showcase-row">
			<div class="showcase-text">
				<h2>{m.landing_workflowTitle()}</h2>
				<p class="body">{m.landing_workflowBody()}</p>
			</div>
			{@render screenshot(shots.workflow)}
		</div>
	</section>

	<section class="showcase" id="reviews">
		<div class="showcase-row">
			<div class="showcase-text">
				<h2>{m.landing_reviewTitle()}</h2>
				<p class="body">{m.landing_reviewBody()}</p>
			</div>
			{@render screenshot(shots.review)}
		</div>
	</section>

	<section class="showcase" id="search">
		<div class="showcase-row">
			<div class="showcase-text">
				<h2>{m.landing_searchTitle()}</h2>
				<p class="body">{m.landing_searchBody()}</p>
			</div>
			{@render screenshot(shots.search)}
		</div>
	</section>

	<section class="showcase" id="documents">
		<div class="showcase-row">
			<div class="showcase-text">
				<h2>{m.landing_documentTitle()}</h2>
				<p class="body">{m.landing_documentBody()}</p>
			</div>
			{@render screenshot(shots.documents)}
		</div>
		<p class="sample-note">{m.landing_sampleDataNote()}</p>
	</section>

	<section class="principles">
		<div class="principle">
			<p class="eyebrow">{m.landing_ownershipEyebrow()}</p>
			<h2>{m.landing_ownershipTitle()}</h2>
			<p class="body">{m.landing_ownershipBody()}</p>
		</div>
		<div class="principle">
			<p class="eyebrow">{m.landing_tradeoffEyebrow()}</p>
			<h2>{m.landing_tradeoffTitle()}</h2>
			<p class="body">{m.landing_tradeoffBody()}</p>
		</div>
		<div class="principle">
			<p class="eyebrow">{m.landing_aiEyebrow()}</p>
			<h2>{m.landing_aiTitle()}</h2>
			<p class="body">{m.landing_aiBody()}</p>
		</div>
	</section>

	<section class="final-cta">
		<p class="eyebrow">{m.landing_ctaEyebrow()}</p>
		<h2>{m.landing_ctaTitle()}</h2>
		<p class="body">{m.landing_ctaBody()}</p>
		<div class="cta-row">
			<Button size="lg" href={REPO_URL}>{m.landing_heroPrimaryCta()}</Button>
			<Button size="lg" variant="outline" href={LOGIN_URL}>{m.landing_tryDemo()}</Button>
		</div>
	</section>

	<footer class="landing-footer">
		<img src="/brand/linchpin-logo.svg" alt="Linchpin" width="4757" height="1100" class="brand-logo footer-logo" />
		<p class="copyright">&copy; {new Date().getFullYear()} Linchpin. {m.landing_footer()}</p>
	</footer>
</div>

<style>
	.landing {
		min-height: 100vh;
		background: var(--public-canvas);
		color: var(--foreground);
	}

	.landing-nav {
		position: sticky;
		top: 0;
		z-index: var(--z-dialog);
		background: var(--public-surface);
		border-bottom: 1px solid var(--public-border);
	}

	.nav-container {
		max-width: var(--public-shell-max);
		margin: 0 auto;
		padding: var(--public-gap-default) var(--public-shell-gutter);
		display: flex;
		justify-content: space-between;
		align-items: center;
	}

	.brand-logo {
		display: block;
		height: var(--spacing-xl);
		width: auto;
	}

	.footer-logo {
		height: var(--spacing-lg);
		margin: 0 auto;
	}

	.eyebrow {
		font-size: var(--public-size-meta);
		line-height: var(--public-lh-meta);
		letter-spacing: var(--public-tracking-meta);
		text-transform: uppercase;
		color: var(--public-accent);
		font-weight: var(--font-weight-semibold);
		margin-bottom: var(--public-gap-default);
	}

	h1,
	h2 {
		font-weight: var(--font-weight-bold);
		color: var(--foreground);
	}

	h1 {
		font-size: var(--public-size-display);
		line-height: var(--public-lh-display);
		letter-spacing: var(--public-tracking-display);
		margin-bottom: var(--public-gap-card);
	}

	h2 {
		font-size: var(--public-size-section);
		line-height: var(--public-lh-section);
		letter-spacing: var(--public-tracking-section);
		margin-bottom: var(--public-gap-default);
	}

	.lede {
		font-size: var(--public-size-lede);
		line-height: var(--public-lh-lede);
		color: var(--muted-foreground);
		margin-bottom: var(--public-gap-section);
		max-width: var(--content-prose);
	}

	.body {
		font-size: var(--public-size-body);
		line-height: var(--public-lh-body);
		color: var(--muted-foreground);
		max-width: var(--content-prose);
	}

	.cta-row {
		display: flex;
		flex-wrap: wrap;
		gap: var(--public-gap-default);
	}

	.hero {
		max-width: var(--public-shell-max);
		margin: 0 auto;
		padding: var(--public-hero-space) var(--public-shell-gutter);
		display: grid;
		gap: var(--public-gap-section);
		align-items: center;
	}

	.hero-image {
		display: block;
		width: auto;
		max-height: 18rem;
		margin: 0 auto;
		filter: drop-shadow(0 20px 26px rgba(26, 58, 92, 0.18));
	}

	@media (width >= 64rem) {
		.hero {
			grid-template-columns: 7fr 5fr;
		}

		.hero-image {
			max-height: 32rem;
		}
	}

	.practice,
	.plans,
	.showcase,
	.principles,
	.final-cta {
		padding: var(--public-section-space) var(--public-shell-gutter);
		max-width: var(--public-shell-max);
		margin: 0 auto;
	}

	.showcase-row {
		display: grid;
		grid-template-columns: 1fr;
		gap: var(--public-gap-section);
		align-items: center;
	}

	.showcase-text {
		max-width: var(--content-prose);
	}

	.shot {
		margin: 0;
		border: 1px solid var(--public-border);
		border-radius: var(--public-panel-radius);
		overflow: hidden;
		box-shadow: var(--public-preview-shadow);
		background: var(--public-surface);
	}

	.shot-scroll {
		overflow-x: auto;
	}

	.shot-scroll:focus-visible {
		outline: var(--focus-ring-width) solid var(--public-accent);
		outline-offset: calc(-1 * var(--focus-ring-offset));
	}

	.shot img {
		display: block;
		width: 100%;
		min-width: 720px;
		height: auto;
	}

	/* Shots with a phone capture show at natural width below 768px instead of the desktop scroll minimum. */
	@media (width < 48rem) {
		.shot-responsive img {
			min-width: 0;
		}
	}

	@media (width >= 64rem) {
		.shot img {
			min-width: 0;
		}
	}

	.sample-note {
		margin-top: var(--public-gap-card);
		font-size: var(--public-size-meta);
		line-height: var(--public-lh-meta);
		color: var(--muted-foreground);
	}

	.plan-grid {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(16rem, 1fr));
		gap: var(--public-gap-section);
		margin-top: var(--public-gap-card);
	}

	.plan {
		padding: var(--public-gap-card);
		border: 1px solid var(--public-border);
		border-radius: var(--public-panel-radius);
		background: var(--public-surface);
	}

	.build-title {
		margin-top: var(--public-gap-section);
		font-size: var(--public-size-h3);
		line-height: var(--public-lh-h3);
		font-weight: var(--font-weight-bold);
	}

	.plan h3 {
		font-size: var(--public-size-h3);
		line-height: var(--public-lh-h3);
		font-weight: var(--font-weight-bold);
	}

	.principles {
		display: grid;
		grid-template-columns: repeat(3, 1fr);
		gap: var(--public-gap-section);
		background: var(--public-warm);
		border-radius: var(--public-panel-radius);
		margin-top: var(--public-section-space);
	}

	.principle h2 {
		font-size: var(--public-size-h3);
		line-height: var(--public-lh-h3);
		letter-spacing: var(--public-tracking-h3);
	}

	.points {
		margin-top: var(--public-gap-default);
		padding-left: 1.25rem;
		color: var(--muted-foreground);
		line-height: var(--public-lh-body);
	}

	.points li + li {
		margin-top: var(--public-gap-compact);
	}

	.final-cta {
		text-align: center;
	}

	.final-cta .body {
		margin: 0 auto var(--public-gap-section);
	}

	.final-cta .cta-row {
		justify-content: center;
	}

	.landing-footer {
		padding: var(--public-gap-section) var(--public-shell-gutter);
		text-align: center;
		border-top: 1px solid var(--public-border);
		background: var(--public-surface);
	}

	.copyright {
		font-size: var(--public-size-meta);
		color: var(--muted-foreground);
		margin-top: var(--public-gap-compact);
	}

	@media (width >= 64rem) {
		.showcase-row {
			grid-template-columns: 5fr 7fr;
		}

	}

	@media (width < 64rem) {
		.principles {
			grid-template-columns: 1fr;
		}
	}
</style>
