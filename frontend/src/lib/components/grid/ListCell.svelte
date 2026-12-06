<script lang="ts">
  import type { ICellProps } from "@svar-ui/svelte-grid";

  let { row, column }: ICellProps = $props();
</script>

{@render row.renderCell(row.record, column.id)}
