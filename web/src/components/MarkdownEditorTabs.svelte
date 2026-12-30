<script lang="ts">
  interface Props {
    /** The panels are `{id}-write` and `{id}-preview`. */
    id: string;
    preview: boolean;
    /** After a click on Write, to go on typing. */
    onWrite: () => void;
  }
  let { id, preview = $bindable(), onWrite }: Props = $props();

  let write: HTMLButtonElement;
  let show: HTMLButtonElement;

  function onkeydown(event: KeyboardEvent) {
    const to = { ArrowLeft: !preview, ArrowRight: !preview, Home: false, End: true }[event.key];
    if (to === undefined || event.ctrlKey || event.altKey || event.metaKey || event.shiftKey) return;
    event.preventDefault();
    preview = to;
    (to ? show : write).focus();
  }

  const tabClass = (on: boolean) => [
    "rounded-md border px-2.5 py-1",
    on ? "border-line bg-canvas font-medium" : "border-transparent text-muted hover:text-ink",
  ];
</script>

<div class="flex gap-1" role="tablist" aria-label="Write or preview" tabindex="-1" {onkeydown}>
  <button
    type="button"
    class={tabClass(!preview)}
    role="tab"
    id="{id}-write-tab"
    aria-controls="{id}-write"
    aria-selected={!preview}
    tabindex={preview ? -1 : 0}
    bind:this={write}
    onclick={(event) => {
      preview = false;
      if (event.detail) onWrite(); // Not for the keyboard, where the focus should stay in the tabs.
    }}
  >
    Write
  </button>
  <button
    type="button"
    class={tabClass(preview)}
    role="tab"
    id="{id}-preview-tab"
    aria-controls={preview ? `${id}-preview` : undefined}
    aria-selected={preview}
    tabindex={preview ? 0 : -1}
    bind:this={show}
    onclick={() => (preview = true)}
  >
    Preview
  </button>
</div>
