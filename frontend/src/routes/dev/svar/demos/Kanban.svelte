<script lang="ts">
	import { Kanban } from '@svar-ui/svelte-kanban';

	const columns = [
		{ id: 'intake', label: 'Intake' },
		{ id: 'active', label: 'Active' },
		{ id: 'review', label: 'Review' },
		{ id: 'closed', label: 'Closed' }
	];
	const cards = [
		{ id: 1, label: 'Northwind: share purchase', column: 'active', priority: 1 },
		{ id: 2, label: 'Globex: lease review', column: 'intake', priority: 2 },
		{ id: 3, label: 'Initech: employment claim', column: 'review', priority: 3 },
		{ id: 4, label: 'Acme: trademark filing', column: 'closed' }
	];
</script>

<div class="h-96"><Kanban {cards} {columns} /></div>
