<script lang="ts">
	import { Editor } from '@svar-ui/svelte-editor';

	const items = [
		{ comp: 'text', key: 'title', label: 'Title' },
		{ comp: 'textarea', key: 'notes', label: 'Notes' },
		{ comp: 'checkbox', key: 'billable', label: 'Billable' }
	];
	const values = { title: 'Northwind: share purchase', notes: 'Draft SPA by Friday.', billable: true };
</script>

<div class="max-w-xl"><Editor {items} {values} /></div>
