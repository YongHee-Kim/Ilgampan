<script lang="ts">
  // Versions of a video, or of sounds too long to decode. Only the current one plays.
  import { onMount, untrack } from "svelte";
  import { mediaElement, MediaSet } from "../lib/playback-media";
  import { playback } from "../lib/playback.svelte";
  import type { Attachment } from "../lib/types";
  import CompareViewerControls from "./CompareViewerControls.svelte";

  interface Props {
    name: string;
    /** Shows the name beside the controls. */
    heading?: boolean;
    kind: "audio" | "video";
    /** The parent makes a new component for other files. */
    versions: Attachment[];
  }
  let { name, heading, kind, versions }: Props = $props();

  let box: HTMLElement;
  const elements: HTMLMediaElement[] = $state([]);
  let player = $state.raw<MediaSet | null>(null);
  let shown = $state(0);

  onMount(() => {
    const set = untrack(
      () =>
        new MediaSet(
          versions.map((v, i) => ({ attachmentId: v.id, label: v.version, media: mediaElement(elements[i]) })),
          playback,
        ),
    );
    set.element = box;
    set.subscribe(() => (shown = set.shown));
    player = set;
    return () => set.destroy();
  });

  // Only the first version loads its length and first picture. The others wait for the first use.
  const preload = (i: number) => (i === 0 ? "metadata" : "none");
</script>

<div bind:this={box}>
  {#if kind === "video"}
    <!-- All in the same box, so that changing version doesn't move the page. -->
    <!-- svelte-ignore a11y_click_events_have_key_events (the play button does the same) -->
    <div class="mb-2 grid bg-surface" role="presentation" onclick={() => player?.toggle()}>
      {#each versions as v, i (v.id)}
        <!-- svelte-ignore a11y_media_has_caption (agents don't send captions) -->
        <video
          bind:this={elements[i]}
          class={["aspect-video max-h-[60vh] w-full object-contain [grid-area:1/1]", i !== shown && "invisible"]}
          src={v.url}
          preload={preload(i)}
          playsinline
          aria-label="{name}, {v.version}"
        ></video>
      {/each}
    </div>
  {:else}
    {#each versions as v, i (v.id)}
      <audio bind:this={elements[i]} src={v.url} preload={preload(i)}></audio>
    {/each}
    <p class="mb-1.5 text-xs text-muted">These sounds are long, so there is a short pause when you change version.</p>
  {/if}
  {#if player}<CompareViewerControls {player} {name} {heading} files={versions} />{/if}
</div>
