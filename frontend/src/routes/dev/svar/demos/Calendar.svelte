<script lang="ts">
	import { Calendar } from '@svar-ui/svelte-calendar';
	import { day } from './mock';

	const events = [
		{ id: 1, start: day(1, 9), end: day(1, 10), text: 'Northwind: engagement call' },
		{ id: 2, start: day(2, 13), end: day(2, 14, 30), text: 'File HST return' },
		{ id: 3, start: day(3, 11), end: day(3, 12), text: 'Limitation date review' }
	];
</script>

<div class="h-[32rem]"><Calendar {events} date={day(1)} view="week" /></div>
