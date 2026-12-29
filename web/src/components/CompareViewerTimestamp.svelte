<script lang="ts">
  // Puts the current position of a player into the comment.
  import type { PlaybackSource } from "../lib/playback.svelte";
  import { playback } from "../lib/playback.svelte";

  interface Props {
    /** Read at the click, because some players exist only after mounting. */
    source: () => PlaybackSource;
    class?: string;
  }
  let { source, class: extra = "" }: Props = $props();
</script>

<button
  type="button"
  class={["grid size-8 shrink-0 place-items-center rounded-md border border-control hover:bg-hover", extra]}
  aria-label="Add timestamp"
  title="Add this moment to your comment (key T)"
  onclick={(e) => {
    if (e.detail) e.currentTarget.blur(); // So that Space plays, and doesn't press this again
    playback.used(source());
    playback.addTimestamp(source());
  }}
>
  <svg class="size-4.5" viewBox="0 0 18 18" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <path d="M14.5 8A6.25 6.25 0 1 0 8 14.5M8.25 4.75v3.5L10.5 9.5M13.5 11v5M11 13.5h5" />
  </svg>
</button>
