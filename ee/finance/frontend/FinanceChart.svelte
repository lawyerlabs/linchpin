<script lang="ts" module>
	// dashedFrom: index of the first estimated point (a partial month or a forecast); drawn dashed.
	export interface ChartSeries { name: string; values: number[]; color: string; dashedFrom?: number }
</script>

<script lang="ts">
	// SVG bar or line chart with its data table. Reusable for any monthly series (e.g. a forecast).
	import * as Table from '#lib/components/ui/table/index.ts';

	let { title, kind, labels, series, format, tableLabel }: {
		title: string;
		kind: 'bar' | 'line';
		labels: string[];
		series: ChartSeries[];
		format: (value: number) => string;
		tableLabel: string;
	} = $props();

	const width = 640, height = 220, pad = 28;
	let all = $derived(series.flatMap((s) => s.values));
	let max = $derived(Math.max(0, ...all));
	let min = $derived(Math.min(0, ...all));
	let span = $derived(max - min || 1);
	let step = $derived((width - pad * 2) / Math.max(labels.length, 1));
	const y = (v: number) => pad + ((max - v) / span) * (height - pad * 2);
	const x = (i: number) => pad + step * i + step / 2;
	let barWidth = $derived((step * 0.8) / Math.max(series.length, 1));
	function points(values: number[], from = 0, to = values.length) {
		return values.slice(from, to).map((v, i) => `${x(i + from)},${y(v)}`).join(' ');
	}
</script>

<figure class="space-y-2">
	<figcaption class="font-medium">{title}</figcaption>
	<div class="flex flex-wrap gap-4 text-sm" aria-hidden="true">
		{#each series as s (s.name)}<span class="flex items-center gap-1"><span class="inline-block size-3 rounded-sm" style:background={s.color}></span>{s.name}</span>{/each}
	</div>
	<svg viewBox="0 0 {width} {height}" class="h-auto w-full" role="img" aria-label={title}>
		<line x1={pad} x2={width - pad} y1={y(0)} y2={y(0)} stroke="currentColor" stroke-opacity="0.3" />
		{#if kind === 'bar'}
			{#each labels as _, i (i)}
				{#each series as s, k (s.name)}
					{@const v = s.values[i] ?? 0}
					<rect x={x(i) - (step * 0.4) + k * barWidth} y={Math.min(y(v), y(0))} width={barWidth} height={Math.abs(y(v) - y(0))} fill={s.color} />
				{/each}
			{/each}
		{:else}
			{#each series as s (s.name)}
				{@const cut = s.dashedFrom ?? s.values.length}
				<polyline points={points(s.values, 0, cut)} fill="none" stroke={s.color} stroke-width="2" />
				{#if cut < s.values.length}<polyline points={points(s.values, Math.max(cut - 1, 0))} fill="none" stroke={s.color} stroke-width="2" stroke-dasharray="5 4" />{/if}
			{/each}
		{/if}
		{#each labels as label, i (i)}
			<text x={x(i)} y={height - 8} text-anchor="middle" font-size="10" fill="currentColor">{label}</text>
		{/each}
	</svg>
	<details>
		<summary class="cursor-pointer text-sm">{tableLabel}</summary>
		<Table.Root aria-label={title}>
			<Table.Header><Table.Row>
				<Table.Head scope="col">{title}</Table.Head>
				{#each series as s (s.name)}<Table.Head scope="col">{s.name}</Table.Head>{/each}
			</Table.Row></Table.Header>
			<Table.Body>
				{#each labels as label, i (i)}
					<Table.Row>
						<Table.Head scope="row">{label}</Table.Head>
						{#each series as s (s.name)}<Table.Cell class="tabular-nums">{format(s.values[i] ?? 0)}</Table.Cell>{/each}
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
	</details>
</figure>
