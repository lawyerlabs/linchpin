<script lang="ts">
	/**
	 * Error, warning, info and success messages on the shadcn Alert, with an optional action and a
	 * close button.
	 *
	 * @example
	 * ```svelte
	 * <ErrorAlert message="Operation failed" onDismiss={() => (error = '')} />
	 * ```
	 */
	import CircleAlert from '@lucide/svelte/icons/circle-alert';
	import CircleCheck from '@lucide/svelte/icons/circle-check';
	import Info from '@lucide/svelte/icons/info';
	import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
	import X from '@lucide/svelte/icons/x';
	import * as Alert from '#lib/components/ui/alert/index.ts';
	import { Button } from '#lib/components/ui/button/index.ts';
	import { cn } from '#lib/utils/cn.ts';
	import * as m from '#lib/paraglide/messages.js';

	interface Props {
		/** The message to display; nothing renders when it is empty. */
		message: string;
		type?: 'error' | 'warning' | 'info' | 'success';
		/** Show a close button (calls `onDismiss`). */
		dismissible?: boolean;
		onDismiss?: () => void;
		action?: { label: string; onClick: () => void };
		class?: string;
	}

	let { message, type = 'error', dismissible = true, onDismiss, action, class: className }: Props = $props();

	const variants = { error: 'destructive', warning: 'warning', success: 'success', info: 'info' } as const;
	const icons = { error: CircleAlert, warning: TriangleAlert, success: CircleCheck, info: Info };
	let Icon = $derived(icons[type]);
</script>

{#if message}
	<Alert.Root variant={variants[type]} aria-live="polite" class={cn('mb-4', className)}>
		<Icon aria-hidden="true" />
		<Alert.Description class="text-inherit">{message}</Alert.Description>
		{#if action}
			<div class="col-start-2 pt-1">
				<Button size="xs" variant="outline" onclick={action.onClick}>{action.label}</Button>
			</div>
		{/if}
		{#if dismissible}
			<Alert.Action class="top-1.5 right-1.5">
				<Button size="icon-xs" variant="ghost" class="text-inherit" onclick={() => onDismiss?.()} aria-label={m.common_close()}>
					<X aria-hidden="true" />
				</Button>
			</Alert.Action>
		{/if}
	</Alert.Root>
{/if}
