<script lang="ts">
	import { Tasklist } from '@svar-ui/svelte-tasklist';

	const value = [
		{ id: 1, content: 'Conflict check', status: 1 },
		{ id: 2, content: 'Engagement letter signed', status: 1 },
		{ id: 3, content: 'Retainer received', status: 0 }
	];
</script>

<div class="max-w-xl"><Tasklist {value} /></div>
