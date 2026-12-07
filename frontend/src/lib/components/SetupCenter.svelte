<script lang="ts">
	import * as Card from '#lib/components/ui/card/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import type { Tenant } from '#lib/api.ts';
	import * as m from '#lib/paraglide/messages.js';

	interface Props {
		tenant: Tenant;
	}

	type SetupTask = {
		id: 'company' | 'invite';
		title: string;
		description: string;
		actionLabel: string;
		href: string;
		completed: boolean;
		status: 'done' | 'next' | 'recommended';
	};

	let { tenant }: Props = $props();

	function hasCompanyProfile(tenantValue: Tenant): boolean {
		const settings = tenantValue.settings ?? {};
		return Boolean(settings.reg_code || settings.address || settings.email || settings.phone);
	}

	let tasks = $derived.by<SetupTask[]>(() => {
		const candidateTasks: SetupTask[] = [
			{
				id: 'company',
				title: m.dashboard_setupTaskCompanyTitle(),
				description: m.dashboard_setupTaskCompanyDesc(),
				actionLabel: m.dashboard_setupTaskCompanyAction(),
				href: `/settings/company?tenant=${tenant.id}`,
				completed: hasCompanyProfile(tenant),
				status: 'recommended'
			},
			{
				id: 'invite',
				title: m.today_setupInviteTitle(),
				description: m.today_setupInviteDesc(),
				actionLabel: m.today_setupInviteAction(),
				href: `/settings/users?tenant=${tenant.id}`,
				// shortcut: use settings?.members_invited once API exposes it; skip task when indeterminate
				completed: !!(tenant.settings as Record<string, unknown> | undefined)?.['members_invited']
					? true
					: false,
				status: 'recommended'
			}
		];

		let nextMarked = false;
		return candidateTasks.map((task) => {
			if (task.completed) {
				return { ...task, status: 'done' };
			}
			if (!nextMarked) {
				nextMarked = true;
				return { ...task, status: 'next' };
			}
			return task;
		});
	});

	let completedCount = $derived(tasks.filter((task) => task.completed).length);
	let completionRatio = $derived(tasks.length === 0 ? 0 : (completedCount / tasks.length) * 100);
	let nextTask = $derived(tasks.find((task) => !task.completed) ?? null);

	function statusVariant(status: SetupTask['status']): 'success' | 'info' | 'pending' {
		if (status === 'done') return 'success';
		if (status === 'next') return 'info';
		return 'pending';
	}

	function statusLabel(status: SetupTask['status']): string {
		switch (status) {
			case 'done':
				return m.dashboard_setupDone();
			case 'next':
				return m.dashboard_setupNext();
			default:
				return m.dashboard_setupRecommended();
		}
	}
</script>

<Card.Root class="setup-center mb-6 relative overflow-hidden p-4">
	<div
		class="setup-center-header grid grid-cols-[minmax(0,_1.4fr)_minmax(250px,_0.8fr)] gap-6 mb-4 items-stretch max-[900px]:grid-cols-1"
	>
		<div class="setup-overview-copy relative">
			<div class="setup-eyebrow text-xs font-bold uppercase text-primary mb-[0.35rem]">
				{m.dashboard_setupCenter()}
			</div>
			<h3>{m.dashboard_setupCenterTitle()}</h3>
			<p>{m.dashboard_setupCenterDesc()}</p>
		</div>

		<div
			class="bg-primary text-primary-foreground setup-progress flex flex-col gap-3 min-w-[220px] p-5 rounded-xl max-[900px]:w-full max-[900px]:min-w-0"
		>
			<div class="setup-progress-label flex justify-between items-baseline text-sm text-muted">
				<span>{m.dashboard_setupProgress()}</span>
				<strong>{completedCount}/{tasks.length}</strong>
			</div>
			<div
				class="bg-background/20 rounded-full setup-progress-bar h-[0.6rem] overflow-hidden"
				aria-hidden="true"
			>
				<div
					class="bg-background setup-progress-fill h-full"
					style={`width: ${completionRatio}%`}
				></div>
			</div>
			<div class="setup-progress-summary text-muted">
				{completedCount}
				{m.dashboard_setupConfigured()}
			</div>
		</div>
	</div>

	{#if nextTask}
		<a
			class="border bg-muted setup-spotlight grid grid-cols-[minmax(0,_1fr)_auto] items-center gap-4 py-4 px-[1.1rem] mb-4 rounded-xl bg-card no-underline max-[900px]:grid-cols-1"
			href={nextTask.href}
		>
			<div class="setup-spotlight-copy">
				<div class="setup-spotlight-meta flex items-center gap-[0.65rem] flex-wrap mb-[0.55rem]">
					<Badge variant={statusVariant(nextTask.status)}>{statusLabel(nextTask.status)}</Badge>
					<span class="setup-spotlight-link font-bold uppercase text-primary"
						>{nextTask.actionLabel}</span
					>
				</div>
				<h4>{nextTask.title}</h4>
				<p>{nextTask.description}</p>
			</div>
			<div
				class="setup-spotlight-mark inline-flex items-center justify-center w-[2.8rem] h-[2.8rem] bg-primary/10 text-primary"
				aria-hidden="true"
			>
				<svg
					xmlns="http://www.w3.org/2000/svg"
					width="20"
					height="20"
					viewBox="0 0 24 24"
					fill="none"
					stroke="currentColor"
					stroke-width="2"
				>
					<path d="M7 17 17 7" />
					<path d="M7 7h10v10" />
				</svg>
			</div>
		</a>
	{/if}

	<div class="setup-task-grid grid grid-cols-[repeat(auto-fit,_minmax(240px,_1fr))] gap-4">
		{#each tasks as task (task.id)}
			<article
				class="setup-task-card flex flex-col gap-[0.85rem] p-[1.15rem] rounded-xl border bg-card"
				class:border-success={task.completed}
				class:border-primary={task.status === 'next'}
			>
				<div
					class="task-icon inline-flex items-center justify-center w-11 h-11 rounded-xl bg-primary/10 text-primary"
					data-kind={task.id}
				>
					{#if task.id === 'company'}
						<svg
							xmlns="http://www.w3.org/2000/svg"
							width="20"
							height="20"
							viewBox="0 0 24 24"
							fill="none"
							stroke="currentColor"
							stroke-width="2"
						>
							<path d="M3 21h18" />
							<path d="M5 21V7l8-4v18" />
							<path d="M19 21V11l-6-4" />
						</svg>
					{/if}
				</div>

				<div class="task-content">
					<div class="task-header flex justify-between gap-2 items-start mb-[0.35rem]">
						<h4>{task.title}</h4>
						<Badge variant={statusVariant(task.status)}>{statusLabel(task.status)}</Badge>
					</div>
					<p>{task.description}</p>
				</div>

				<a class="task-link mt-auto font-semibold no-underline" href={task.href}>
					{task.actionLabel}
				</a>
			</article>
		{/each}
	</div>
</Card.Root>
