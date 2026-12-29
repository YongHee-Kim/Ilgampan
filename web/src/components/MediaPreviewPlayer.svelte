<script lang="ts">
  // A single sound or video, with the browser's own controls.
  import { onMount, untrack } from "svelte";
  import { mediaElement, MediaSet } from "../lib/playback-media";
  import { playback } from "../lib/playback.svelte";
  import type { Attachment } from "../lib/types";

  interface Props {
    /** The parent makes a new component for another file. */
    attachment: Attachment;
    label: string;
    onfailed: () => void;
  }
  let { attachment, label, onfailed }: Props = $props();

  let element = $state.raw<HTMLMediaElement>()!;
  let player: MediaSet;

  onMount(() => {
    const { id, version } = untrack(() => attachment);
    player = new MediaSet([{ attachmentId: id, label: version, media: mediaElement(element) }], playback);
    player.element = element;
    // The error may have come before this listener.
    if (element.error) onfailed();
    return () => player.destroy();
  });
</script>

{#if attachment.media_type === "video"}
  <!-- svelte-ignore a11y_media_has_caption (agents don't send captions) -->
  <video
    bind:this={element}
    class="max-h-96 max-w-full rounded-md border border-line bg-surface"
    src={attachment.url}
    controls
    preload="metadata"
    playsinline
    aria-label={label}
    onerror={onfailed}
  ></video>
{:else}
  <audio
    bind:this={element}
    class="h-10 w-full max-w-lg"
    src={attachment.url}
    controls
    preload="metadata"
    aria-label={label}
    onerror={onfailed}
  ></audio>
{/if}
<div class="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1">
  <p class="min-w-0 text-xs break-all text-muted">{label}</p>
  <button
    type="button"
    class="rounded-md border border-control px-2.5 py-1 hover:bg-hover"
    title="Add this moment to your comment (key T)"
    onclick={(e) => {
      if (e.detail) e.currentTarget.blur(); // So that Space plays, and doesn't press this again
      playback.used(player);
      playback.addTimestamp(player);
    }}>Add timestamp</button
  >
</div>
