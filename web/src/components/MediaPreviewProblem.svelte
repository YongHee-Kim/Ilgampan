<script lang="ts">
  // Says why a picture, sound or video didn't load. The load error doesn't say, so the board is asked.
  import { mediaStatus } from "../lib/api";
  import type { Attachment } from "../lib/types";
  import MediaPreviewDownload from "./MediaPreviewDownload.svelte";

  interface Props {
    attachment: Attachment;
    /** The version, to name it in a comparison. */
    name?: string;
    /** The board couldn't be reached and now answers, so the file is worth loading again. */
    onback: () => void;
  }
  let { attachment, name, onback }: Props = $props();

  const RETRY_MS = 3000;
  /** The board's status for the file, 0 if it can't be reached, or null until this is known. */
  let status = $state<number | null>(null);
  const problem = $derived.by(() => {
    if (status === null) return "";
    const what = name ? `the file for “${name}”` : "the file";
    if (status === 404) return `${what[0].toUpperCase()}${what.slice(1)} is missing from the board.`;
    if (status === 0) return `Can't reach the board to load ${what}.`;
    if (status >= 400) return `The board couldn't read ${what}.`;
    return `This browser can't show ${name ? `“${name}”` : "the file"}.`;
  });

  $effect(() => {
    const { url } = attachment;
    const abort = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    let lost = false;
    async function ask() {
      const answer = await mediaStatus(url, abort.signal);
      if (abort.signal.aborted) return;
      if (lost && answer !== 0) return onback();
      status = answer;
      if (answer === 0) {
        lost = true;
        timer = setTimeout(ask, RETRY_MS);
      }
    }
    void ask();
    return () => {
      abort.abort();
      clearTimeout(timer);
    };
  });
</script>

<MediaPreviewDownload {attachment} />
{#if problem}<span class="block text-fail">{problem}</span>{/if}
