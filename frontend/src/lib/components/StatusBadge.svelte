<script lang="ts" module>
	import type { BadgeVariant } from '#lib/components/ui/badge/index.ts';

	export interface StatusConfig {
		/** Badge variant for this status (DESIGN.md status colours). */
		variant: BadgeVariant;
		/** Display label for this status */
		label: string;
	}
</script>

<script lang="ts">
	/**
	 * Status badge: maps a status value to a label and a shadcn Badge variant.
	 * Used across status displays.
	 */
	import { Badge } from '#lib/components/ui/badge/index.ts';

	interface Props {
		/** Current status value */
		status: string;
		/** Maps status values to their variant and label */
		config: Record<string, StatusConfig>;
	}

	let { status, config }: Props = $props();

	let statusConfig = $derived<StatusConfig>(config[status] ?? { variant: 'secondary', label: status });
</script>

<Badge variant={statusConfig.variant}>{statusConfig.label}</Badge>
