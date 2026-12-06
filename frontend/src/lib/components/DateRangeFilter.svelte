<script lang="ts">
	/**
	 * Date range filter component with preset options and custom date inputs.
	 * Supports common presets like "Last 7 Days", "This Month", "This Year" etc.
	 *
	 * @example
	 * ```svelte
	 * <DateRangeFilter
	 *   bind:fromDate
	 *   bind:toDate
	 *   onchange={(from, to) => loadData(from, to)}
	 * />
	 * ```
	 */
	import X from '@lucide/svelte/icons/x';
	import { Button } from '#lib/components/ui/button/index.ts';
	import { Input } from '#lib/components/ui/input/index.ts';
	import * as NativeSelect from '#lib/components/ui/native-select/index.ts';
	import * as m from '#lib/paraglide/messages.js';
	import { type DatePreset, calculateDateRange, getTodayISO } from '#lib/utils/dates.js';

	/**
	 * Props for DateRangeFilter component
	 */
	interface Props {
		/** Start date in ISO format (YYYY-MM-DD), bindable */
		fromDate?: string;
		/** End date in ISO format (YYYY-MM-DD), bindable */
		toDate?: string;
		/** Callback when dates change */
		onchange?: (from: string, to: string) => void;
		/** Show preset dropdown (Today, Last 7 Days, etc.) */
		showPresets?: boolean;
	}

	let {
		fromDate = $bindable(''),
		toDate = $bindable(''),
		onchange,
		showPresets = true
	}: Props = $props();

	let selectedPreset = $state<DatePreset | 'CUSTOM'>('ALL_TIME');

	const presets: { value: DatePreset | 'CUSTOM'; label: () => string }[] = [
		{ value: 'ALL_TIME', label: () => m.filter_allTime() },
		{ value: 'TODAY', label: () => m.filter_today() },
		{ value: 'LAST_7_DAYS', label: () => m.filter_last7Days() },
		{ value: 'LAST_30_DAYS', label: () => m.filter_last30Days() },
		{ value: 'THIS_MONTH', label: () => m.dashboard_thisMonth() },
		{ value: 'THIS_QUARTER', label: () => m.dashboard_thisQuarter() },
		{ value: 'THIS_YEAR', label: () => m.dashboard_thisYear() },
		{ value: 'CUSTOM', label: () => m.dashboard_custom() }
	];

	function handlePresetChange(preset: DatePreset | 'CUSTOM') {
		selectedPreset = preset;

		if (preset === 'CUSTOM') {
			// Don't change dates, let user input them
			if (!fromDate) fromDate = getTodayISO();
			if (!toDate) toDate = getTodayISO();
		} else if (preset === 'ALL_TIME') {
			fromDate = '';
			toDate = '';
		} else {
			const range = calculateDateRange(preset);
			fromDate = range.from;
			toDate = range.to;
		}

		onchange?.(fromDate, toDate);
	}

	function handleDateChange(field: 'from' | 'to', value: string) {
		if (field === 'from') {
			fromDate = value;
		} else {
			toDate = value;
		}
		selectedPreset = 'CUSTOM';
		onchange?.(fromDate, toDate);
	}

	function clearDates() {
		fromDate = '';
		toDate = '';
		selectedPreset = 'ALL_TIME';
		onchange?.('', '');
	}

	// Determine preset based on current dates
	// Sync preset with empty dates (but don't assign state in effect for other cases)
	$effect(() => {
		if (!fromDate && !toDate && selectedPreset !== 'ALL_TIME') {
			selectedPreset = 'ALL_TIME';
		}
	});
</script>

<div class="flex flex-wrap items-center gap-3" data-testid="date-range-filter">
	{#if showPresets}
		<NativeSelect.Root
			bind:value={selectedPreset}
			onchange={(e) => handlePresetChange(e.currentTarget.value as DatePreset | 'CUSTOM')}
			aria-label={m.filter_dateRange()}
			data-testid="preset-select"
		>
			{#each presets as preset (preset.value)}
				<NativeSelect.Option value={preset.value}>{preset.label()}</NativeSelect.Option>
			{/each}
		</NativeSelect.Root>
	{/if}

	{#if selectedPreset === 'CUSTOM' || !showPresets}
		<div class="flex flex-wrap items-center gap-2">
			<label class="text-muted-foreground flex items-center gap-1.5 text-xs whitespace-nowrap">
				{m.common_from()}
				<Input
					id="from-date"
					type="date"
					class="w-auto"
					bind:value={fromDate}
					onchange={(e) => handleDateChange('from', e.currentTarget.value)}
					data-testid="from-date"
				/>
			</label>
			<label class="text-muted-foreground flex items-center gap-1.5 text-xs whitespace-nowrap">
				{m.common_to()}
				<Input
					id="to-date"
					type="date"
					class="w-auto"
					bind:value={toDate}
					onchange={(e) => handleDateChange('to', e.currentTarget.value)}
					data-testid="to-date"
				/>
			</label>
			{#if fromDate || toDate}
				<Button
					variant="ghost"
					size="icon-sm"
					onclick={clearDates}
					title={m.filter_clearDates()}
					aria-label={m.filter_clearDates()}
				>
					<X aria-hidden="true" />
				</Button>
			{/if}
		</div>
	{/if}
</div>
