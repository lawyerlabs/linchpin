<script lang="ts">
	import { Grid } from '@svar-ui/svelte-grid';
	import { formatCurrency } from '#lib/utils/formatting.ts';
	import { invoices } from './mock';

	// Read-only ledger list: no `editor` on any column (plan rule 5).
	const columns = [
		{ id: 'number', header: 'Number', width: 150, sort: true },
		{ id: 'client', header: 'Client', flexgrow: 1, sort: true },
		{ id: 'due', header: 'Due', width: 120, sort: true },
		{ id: 'status', header: 'Status', width: 120, sort: true },
		{
			id: 'amount',
			header: 'Amount (CAD)',
			width: 150,
			sort: true,
			css: 'text-right tabular-nums',
			template: (v: string) => formatCurrency(v)
		}
	];
</script>

<div class="h-80"><Grid data={invoices} {columns} select multiselect={false} /></div>
