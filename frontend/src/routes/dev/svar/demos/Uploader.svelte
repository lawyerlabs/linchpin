<script lang="ts">
	import { Uploader, UploaderList, type IUploaderFile } from '@svar-ui/svelte-uploader';
	import { Button } from '#lib/components/ui/button/index.ts';

	let data = $state<IUploaderFile[]>([]);
</script>

<div class="[&_input[type=file]]:hidden">
	<Uploader bind:data uploadURL={async () => ({})}>
		{#snippet children({ open })}
			<div class="border-input flex items-center gap-2 rounded-lg border border-dashed p-4">
				<Button variant="outline" onclick={() => open()}>Choose files</Button>
				<span>or drop files here</span>
			</div>
		{/snippet}
	</Uploader>
</div>
<UploaderList bind:data />
