<script lang="ts">
	import { pluginManager, type PluginSlotRegistration } from './manager';
	import { resolvePluginFrontendComponent } from './componentRegistry';

	interface Props {
		/** The slot name to render (e.g., "dashboard.widgets", "matter.sidebar") */
		name: string;
		/** Props to pass to slot components */
		props?: Record<string, unknown>;
		/** Fallback content if no plugins register for this slot */
		fallback?: import('svelte').Snippet;
	}

	let { name, props = {}, fallback }: Props = $props();

	let registrations = $state<PluginSlotRegistration[]>([]);

	// Subscribe to plugin manager changes
	$effect(() => {
		const unsubscribe = pluginManager.subscribe(() => {
			registrations = pluginManager.getSlotRegistrations(name);
		});

		return unsubscribe;
	});
</script>

{#snippet declarativeSlotItem(registration: PluginSlotRegistration)}
	{#if registration.path}
		<a
			class={`plugin-slot-item plugin-slot-item-${registration.kind}`}
			href={registration.path}
			data-plugin-id={registration.pluginId}
			data-plugin-name={registration.pluginName}
		>
			<span class="plugin-slot-text">
				<span class="plugin-slot-title">{registration.label}</span>
				{#if registration.description}
					<span class="plugin-slot-description">{registration.description}</span>
				{/if}
			</span>
			{#if registration.badge}
				<span class="plugin-slot-badge">{registration.badge}</span>
			{/if}
		</a>
	{:else}
		<section
			class={`plugin-slot-item plugin-slot-item-${registration.kind}`}
			data-plugin-id={registration.pluginId}
			data-plugin-name={registration.pluginName}
		>
			<span class="plugin-slot-text">
				<span class="plugin-slot-title">{registration.label}</span>
				{#if registration.description}
					<span class="plugin-slot-description">{registration.description}</span>
				{/if}
			</span>
			{#if registration.badge}
				<span class="plugin-slot-badge">{registration.badge}</span>
			{/if}
		</section>
	{/if}
{/snippet}

{#if registrations.length > 0}
	<div class="plugin-slot" data-slot={name}>
		{#each registrations as registration (registration.pluginId + registration.componentName)}
			{@const PluginComponent = resolvePluginFrontendComponent(registration)}
			{#if PluginComponent}
				<svelte:boundary>
					<PluginComponent {...props} {registration} />

					{#snippet failed()}
						{@render declarativeSlotItem(registration)}
					{/snippet}
				</svelte:boundary>
			{:else}
				{@render declarativeSlotItem(registration)}
			{/if}
		{/each}
	</div>
{:else if fallback}
	{@render fallback()}
{/if}

<style>
	.plugin-slot {
		display: grid;
		gap: calc(var(--spacing-xs) * 3);
	}

	.plugin-slot-item {
		align-items: center;
		background: var(--color-surface);
		border: 1px solid var(--color-border, var(--color-border));
		border-radius: var(--legacy-radius-sm);
		color: inherit;
		display: flex;
		gap: calc(var(--spacing-xs) * 3);
		justify-content: space-between;
		min-height: var(--spacing-2xl);
		padding: calc(var(--spacing-xs) * 3);
		text-decoration: none;
	}

	.plugin-slot-item-link,
	.plugin-slot-item-action {
		cursor: pointer;
	}

	.plugin-slot-item-link:hover,
	.plugin-slot-item-action:hover {
		border-color: var(--color-focus);
	}

	.plugin-slot-text {
		display: grid;
		gap: var(--spacing-xs);
		min-width: 0;
	}

	.plugin-slot-title,
	.plugin-slot-description {
		overflow-wrap: anywhere;
	}

	.plugin-slot-title {
		font-weight: var(--font-weight-semibold);
	}

	.plugin-slot-description {
		color: var(--color-muted, var(--color-text-muted));
		font-size: var(--legacy-text-base);
	}

	.plugin-slot-badge {
		background: var(--color-accent-subtle, var(--color-primary-soft));
		border-radius: var(--radius-pill);
		color: var(--color-accent, var(--color-primary-dark));
		flex: 0 0 auto;
		font-size: var(--legacy-text-xs);
		font-weight: var(--font-weight-semibold);
		line-height: 1;
		max-width: 12rem;
		overflow-wrap: anywhere;
		padding: calc(var(--spacing-xs) * 1.5) var(--spacing-sm);
	}
</style>
