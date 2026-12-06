<script lang="ts">
	import { FilterBuilder } from '@svar-ui/svelte-filter';
	import type { ComponentProps } from 'svelte';

	type Props = ComponentProps<typeof FilterBuilder>;
	const fields: NonNullable<Props['fields']> = [
		{ id: 'client', label: 'Client', type: 'text' },
		{ id: 'status', label: 'Status', type: 'text' },
		{ id: 'amount', label: 'Amount', type: 'number' },
		{ id: 'due', label: 'Due date', type: 'date' }
	];
	const options = {
		client: ['Northwind Holdings', 'Acme Legal Services', 'Globex Ltd'],
		status: ['Draft', 'Sent', 'Paid', 'Overdue']
	};
	let value: NonNullable<Props['value']> = $state({ glue: 'and', rules: [{ field: 'status', filter: 'equal', value: 'Overdue' }] });
</script>

<FilterBuilder {fields} {options} {value} onchange={(ev) => (value = ev.value)} />
