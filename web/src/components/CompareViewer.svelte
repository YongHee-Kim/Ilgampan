<script lang="ts">
  // One set. Its versions are compared by type, so a set of mixed types shows several comparisons.
  import { canDecode, compareGroups } from "../lib/playback-groups";
  import type { Attachment } from "../lib/types";
  import CompareViewerAudio from "./CompareViewerAudio.svelte";
  import CompareViewerMedia from "./CompareViewerMedia.svelte";
  import ImageCompare from "./ImageCompare.svelte";
  import MediaPreview from "./MediaPreview.svelte";

  interface Props {
    /** The name of the set. */
    name: string;
    versions: Attachment[];
  }
  let { name, versions }: Props = $props();

  const groups = $derived(compareGroups(versions));
  /** Only sound: one line without a frame, because a review can have many. */
  const line = $derived(groups.length === 1 && groups[0].kind === "audio");
</script>

<section class={["min-w-0", line ? "sound" : "rounded-md border border-line px-3 py-2"]} aria-label={name}>
  {#if !line}<h3 class="mb-1.5 font-medium break-words">{name}</h3>{/if}
  <div class="flex flex-col gap-3">
    <!-- Keyed by the files, so fetching the issue again doesn't stop the sound. -->
    {#each groups as group (group.key)}
      {#if group.kind === "image"}
        <ImageCompare {name} versions={group.attachments} />
      {:else if group.kind === "audio" && canDecode(group.attachments)}
        <CompareViewerAudio {name} heading={line} versions={group.attachments} />
      {:else if group.kind === "single"}
        <MediaPreview attachment={group.attachments[0]} />
      {:else}
        <CompareViewerMedia {name} heading={line} kind={group.kind} versions={group.attachments} />
      {/if}
    {/each}
  </div>
</section>

<style>
  /* Lines of sound sit closer together than framed sets. The parent leaves 0.75rem between its children. */
  .sound + :global(.sound) {
    margin-top: -0.375rem;
  }
</style>
