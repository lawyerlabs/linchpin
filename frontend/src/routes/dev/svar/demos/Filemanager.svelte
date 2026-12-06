<script lang="ts">
	import { Filemanager, type IEntity } from '@svar-ui/svelte-filemanager';
	import { day } from './mock';

	const data: IEntity[] = [
		{ id: '/Matters', type: 'folder', date: day(1) },
		{ id: '/Matters/Northwind', type: 'folder', date: day(1) },
		{ id: '/Matters/Northwind/engagement-letter.pdf', type: 'file', size: 182000, date: day(2) },
		{ id: '/Matters/Northwind/invoice-0141.pdf', type: 'file', size: 64000, date: day(3) },
		{ id: '/Receipts', type: 'folder', date: day(4) },
		{ id: '/Receipts/2026-11-statement.csv', type: 'file', size: 12000, date: day(4) }
	];
	// File-type icons come from our own set, not the SVAR CDN default.
</script>

<div class="h-96"><Filemanager {data} icons="simple" /></div>
