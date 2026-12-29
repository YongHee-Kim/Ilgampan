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
</script>

<section class="min-w-0 rounded-md border border-line px-3 py-2" aria-label={name}>
  <h3 class="mb-1.5 font-medium break-words">{name}</h3>
  <div class="flex flex-col gap-3">
    <!-- Keyed by the files, so fetching the issue again doesn't stop the sound. -->
    {#each groups as group (group.key)}
      {#if group.kind === "image"}
        <ImageCompare {name} versions={group.attachments} />
      {:else if group.kind === "audio" && canDecode(group.attachments)}
        <CompareViewerAudio {name} versions={group.attachments} />
      {:else if group.kind === "single"}
        <MediaPreview attachment={group.attachments[0]} />
      {:else}
        <CompareViewerMedia {name} kind={group.kind} versions={group.attachments} />
      {/if}
    {/each}
  </div>
</section>
