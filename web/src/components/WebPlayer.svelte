<script lang="ts">
  // A file that only a web player can play, such as sheet music. Until one is found, it is a download.
  import { onMount, untrack } from "svelte";
  import { MediaSet } from "../lib/playback-media";
  import { playback } from "../lib/playback.svelte";
  import { findPlayer, mountPlayer } from "../lib/players";
  import type { Attachment, WebPlayer } from "../lib/types";
  import CompareViewerControls from "./CompareViewerControls.svelte";
  import MediaPreviewDownload from "./MediaPreviewDownload.svelte";

  interface Props {
    /** The parent makes a new component for another file. */
    attachment: Attachment;
  }
  let { attachment }: Props = $props();

  const SHOWN_WARNINGS = 3;

  let box: HTMLElement;
  let extras: HTMLElement;
  let found = $state.raw<WebPlayer | null>(null);
  let player = $state.raw<MediaSet | null>(null);
  let warnings = $state.raw<readonly string[]>([]);
  let problem = $state("");

  const name = $derived(attachment.version || attachment.filename);

  onMount(() => {
    const file = untrack(() => attachment);
    let gone = false;
    void open();
    async function open() {
      found = await findPlayer(file);
      if (!found || gone) return;
      try {
        const media = await mountPlayer(found, file, extras);
        if (gone) return media.destroy();
        const set = new MediaSet([{ attachmentId: file.id, label: file.version || file.filename, media }], playback);
        set.element = box;
        warnings = media.warnings;
        player = set;
      } catch (error) {
        problem = error instanceof Error ? error.message : String(error);
      }
    }
    return () => {
      gone = true;
      player?.destroy();
    };
  });
</script>

<div bind:this={box} class={["min-w-0", found && "max-w-2xl"]}>
  <p>
    {#if attachment.version}<span class="mr-1">{attachment.version}:</span>{/if}
    <MediaPreviewDownload {attachment} />
    {#if found}
      <span class="text-xs text-muted" title={found.version}>
        · {found.name}{#if !player && !problem}{" "}is opening it…{/if}
      </span>
    {/if}
  </p>
  <div bind:this={extras}></div>
  {#if player}
    <div class="mt-1.5"><CompareViewerControls {player} {name} files={[attachment]} /></div>
  {/if}
  {#if problem}<p class="mt-1 text-fail" role="status">{problem}</p>{/if}
  {#if warnings.length}
    <ul class="mt-1 text-xs break-words text-muted" aria-label="Warnings for {name}">
      {#each warnings.slice(0, SHOWN_WARNINGS) as warning, i (i)}<li>{warning}</li>{/each}
    </ul>
    {#if warnings.length > SHOWN_WARNINGS}
      <details class="text-xs break-words text-muted">
        <summary class="cursor-pointer">{warnings.length - SHOWN_WARNINGS} more</summary>
        <ul>
          {#each warnings.slice(SHOWN_WARNINGS) as warning, i (i)}<li>{warning}</li>{/each}
        </ul>
      </details>
    {/if}
  {/if}
</div>
