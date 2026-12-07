<script lang="ts" generics="T extends { id: string }">
  import { Grid, type IRow } from "@svar-ui/svelte-grid";
  import { FilterBuilder, createFilter } from "@svar-ui/svelte-filter";
  import type { ComponentProps, Snippet } from "svelte";
  import { MediaQuery } from "svelte/reactivity";
  import SvarRoot from "#lib/components/svar/SvarRoot.svelte";
  import * as m from "#lib/paraglide/messages.js";
  import ListCell from "./ListCell.svelte";

  type Column = {
    id: string;
    header: string;
    width: number;
    filter?: boolean;
    compare?: (a: T, b: T) => number;
    /** Hide this column below the given Tailwind breakpoint (sm=640px, md=768px). */
    hideBelow?: 'sm' | 'md';
  };
  let {
    label,
    items,
    columns,
    cell,
  }: {
    label: string;
    items: T[];
    columns: Column[];
    cell: Snippet<[T, string]>;
  } = $props();

  const belowSm = new MediaQuery("max-width: 639px");
  const belowMd = new MediaQuery("max-width: 767px");

  function isVisible(col: Column): boolean {
    if (col.hideBelow === 'sm' && belowSm.current) return false;
    if (col.hideBelow === 'md' && belowMd.current) return false;
    return true;
  }

  type FilterProps = ComponentProps<typeof FilterBuilder>;
  let value = $state<FilterProps["value"]>({ glue: "and", rules: [] });
  let visibleColumns = $derived(columns.filter(isVisible));
  let fields = $derived(
    visibleColumns
      .filter((c) => c.filter)
      .map((c) => ({ id: c.id, label: c.header, type: "text" as const })),
  );
  let predicate = $derived(createFilter(value, {}, fields));
  let data = $derived(
    items
      .filter(predicate)
      .map((record) => ({ id: record.id, record, renderCell: cell })),
  );
  let gridHost: HTMLDivElement;
  $effect(() => {
    gridHost?.querySelector('[role="grid"]')?.setAttribute("aria-label", label);
  });
  let gridWidth = $derived(
    visibleColumns.reduce((sum, column) => sum + column.width, 18),
  );
  let gridColumns = $derived(
    visibleColumns.map((c) => ({
      id: c.id,
      header: c.header,
      width: c.width,
      cell: ListCell,
      sort: c.compare
        ? (a: IRow, b: IRow) => c.compare!(a.record, b.record)
        : false,
    })),
  );
</script>

<section aria-label={label} class="min-w-0">
  <SvarRoot>
    <details class="p-2">
      <summary class="w-fit cursor-pointer">{m.common_filter()}</summary>
      <FilterBuilder {fields} {value} onchange={(ev) => (value = ev.value)} />
    </details>
    <div class="overflow-x-auto" bind:this={gridHost}>
      <div
        style:min-width={gridWidth + "px"}
        style:height={`min(65vh, ${Math.max(2, data.length + 1) * 56 + 18}px)`}
      >
        <Grid
          {data}
          columns={gridColumns}
          sizes={{ rowHeight: 56, headerHeight: 56 }}
        />
      </div>
    </div>
  </SvarRoot>
</section>
