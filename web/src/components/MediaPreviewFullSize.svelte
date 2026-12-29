<script lang="ts">
  // Shows its content over the whole window, with scrolling. Escape or a click outside closes it.
  import { onMount, type Snippet } from "svelte";

  interface Props {
    label: string;
    onclose: () => void;
    children: Snippet;
  }
  let { label, onclose, children }: Props = $props();

  let dialog: HTMLDialogElement;
  onMount(() => dialog.showModal());
</script>

<dialog
  bind:this={dialog}
  class="m-auto max-h-[96vh] max-w-[96vw] flex-col rounded-md border border-line bg-canvas text-ink backdrop:bg-black/70 open:flex"
  closedby="any"
  aria-label={label}
  {onclose}
>
  <div class="flex items-center gap-3 border-b border-line px-3 py-1.5">
    <p class="min-w-0 flex-1 truncate font-medium">{label}</p>
    <button type="button" class="rounded-md border border-control px-2.5 py-1 hover:bg-hover" onclick={() => dialog.close()}
      >Close</button
    >
  </div>
  <!-- svelte-ignore a11y_no_noninteractive_tabindex (so the arrow keys can scroll it) -->
  <div class="min-h-0 overflow-auto" tabindex="0">{@render children()}</div>
</dialog>
