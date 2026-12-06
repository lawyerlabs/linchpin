<script lang="ts">
	import { Gantt } from '@svar-ui/svelte-gantt';
	import { day } from './mock';

	const tasks = [
		{ id: 1, text: 'Northwind: share purchase', start: day(1), end: day(19), progress: 40, type: 'summary', open: true, parent: 0 },
		{ id: 2, text: 'Due diligence', start: day(1), end: day(8), progress: 80, parent: 1, type: 'task' },
		{ id: 3, text: 'Draft SPA', start: day(8), end: day(15), progress: 20, parent: 1, type: 'task' },
		{ id: 4, text: 'Closing', start: day(19), end: day(19), progress: 0, parent: 1, type: 'milestone' }
	];
	const links = [
		{ id: 1, source: 2, target: 3, type: 'e2s' },
		{ id: 2, source: 3, target: 4, type: 'e2s' }
	];
	const scales = [
		{ unit: 'month', step: 1, format: '%F %Y' },
		{ unit: 'day', step: 1, format: '%j' }
	];
</script>

<div class="h-96"><Gantt {tasks} {links} {scales} /></div>
