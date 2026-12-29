<script lang="ts">
  import { onDestroy, untrack } from "svelte";
  import { AudioSet } from "../lib/audio/audio-set";
  import { output, pool } from "../lib/audio/output";
  import { playback } from "../lib/playback.svelte";
  import type { Attachment } from "../lib/types";
  import CompareViewerControls from "./CompareViewerControls.svelte";

  interface Props {
    name: string;
    /** Shows the name beside the controls. */
    heading?: boolean;
    /** The parent makes a new component for other files. */
    versions: Attachment[];
  }
  let { name, heading, versions }: Props = $props();

  // Nothing is downloaded until the first use.
  const player = untrack(
    () =>
      new AudioSet(
        versions.map((v) => ({ attachmentId: v.id, label: v.version, url: v.url })),
        pool,
        output,
        playback,
      ),
  );
  onDestroy(() => player.destroy());
</script>

<div bind:this={player.element}>
  <CompareViewerControls {player} {name} {heading} files={versions} />
</div>
