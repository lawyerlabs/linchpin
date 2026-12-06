<script lang="ts">
	import { Comments } from '@svar-ui/svelte-comments';
	import { day } from './mock';

	const users = [
		{ id: 1, name: 'Alex Morgan' },
		{ id: 2, name: 'Sam Patel' }
	];
	const value = [
		{ id: 1, user: 1, content: 'Client sent the signed engagement letter.', date: day(1, 9, 30) },
		{ id: 2, user: 2, content: 'Thanks. Opening the matter now.', date: day(1, 10, 5) }
	];
</script>

<div class="max-w-xl"><Comments {value} {users} activeUser={1} /></div>
