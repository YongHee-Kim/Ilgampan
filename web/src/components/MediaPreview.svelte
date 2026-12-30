<script lang="ts">
  // One file that isn't compared with another.
  import type { Attachment } from "../lib/types";
  import MediaPreviewDownload from "./MediaPreviewDownload.svelte";
  import MediaPreviewFullSize from "./MediaPreviewFullSize.svelte";
  import MediaPreviewPlayer from "./MediaPreviewPlayer.svelte";
  import MediaPreviewProblem from "./MediaPreviewProblem.svelte";

  interface Props {
    attachment: Attachment;
  }
  let { attachment }: Props = $props();

  // The file whose preview failed, so that another file gets a fresh start.
  let failedId = $state<number | null>(null);
  const failed = $derived(failedId === attachment.id);
  let large = $state(false);

  const type = $derived(attachment.media_type);
  const label = $derived(attachment.version ? `${attachment.version}, ${attachment.filename}` : attachment.filename);
</script>

<div class="min-w-0">
  {#if type === "image" && !failed}
    <button
      type="button"
      class="block max-w-full cursor-zoom-in"
      aria-label="View {label} at full size"
      onclick={() => (large = true)}
    >
      <img
        class="max-h-96 max-w-full rounded-md border border-line"
        src={attachment.url}
        alt={label}
        loading="lazy"
        onerror={() => (failedId = attachment.id)}
      />
    </button>
    <p class="mt-1 text-xs break-all text-muted">{label}</p>
    {#if large}
      <MediaPreviewFullSize {label} onclose={() => (large = false)}>
        <img class="max-w-none" src={attachment.url} alt={label} />
      </MediaPreviewFullSize>
    {/if}
  {:else if (type === "audio" || type === "video") && !failed}
    {#key attachment.id}
      <MediaPreviewPlayer {attachment} {label} onfailed={() => (failedId = attachment.id)} />
    {/key}
  {:else}
    <!-- T11: if a web player takes this extension, show it here. Without one, show this link. -->
    <p>
      {#if attachment.version}<span class="mr-1">{attachment.version}:</span>{/if}
      {#if failed}
        <MediaPreviewProblem {attachment} onback={() => (failedId = null)} />
      {:else}
        <MediaPreviewDownload {attachment} />
      {/if}
    </p>
  {/if}
</div>
