<script lang="ts">
  // What an edit of the description changed, line by line.
  import { lineDiff } from "../lib/line-diff";

  interface Props {
    before: string;
    after: string;
  }
  let { before, after }: Props = $props();

  const rows = $derived(lineDiff(before, after));
</script>

<div
  class="mt-1 mb-2 max-h-96 overflow-y-auto rounded-md border border-line bg-canvas py-1 font-mono break-words whitespace-pre-wrap text-ink"
  role="group"
  aria-label="Changes of the description"
>
  {#each rows as row, i (i)}
    {#if row.kind === "skipped"}
      <div class="px-2 text-muted">… {row.count} unchanged lines</div>
    {:else if row.kind === "old"}
      <div class="bg-fail-soft px-2 text-fail">− <del class="no-underline">{row.text}</del></div>
    {:else if row.kind === "new"}
      <div class="bg-pass-soft px-2 text-pass">+ <ins class="no-underline">{row.text}</ins></div>
    {:else}
      <div class="px-2">{"  " + row.text}</div>
    {/if}
  {:else}
    <div class="px-2 text-muted">Only line endings changed.</div>
  {/each}
</div>
