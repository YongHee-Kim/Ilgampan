<script lang="ts">
  import { renderMarkdown } from "../lib/markdown";
  import { playback } from "../lib/playback.svelte";
  import type { TimestampMatch } from "../lib/timestamps";
  import { showToast } from "../lib/toast.svelte";
  import type { Attachment } from "../lib/types";

  interface Props {
    text: string;
    /** Of the whole issue. A timestamp of any other attachment stays plain text. */
    attachments: Attachment[];
  }
  let { text, attachments }: Props = $props();

  // Both are strings, so that a refetch with the same content doesn't rebuild the text and lose the selection.
  const body = $derived(text);
  const playable = $derived(
    JSON.stringify(
      attachments
        .filter((a) => a.media_type !== "image")
        .map((a) => [a.id, { label: a.version || a.filename, name: a.set ? `${a.set}, ${a.version}` : a.filename }]),
    ),
  );

  function show(element: HTMLElement) {
    const files = new Map<number, { label: string; name: string }>(JSON.parse(playable));

    function timestamp({ clock, ref }: TimestampMatch): Node | null {
      const file = files.get(ref.attachmentId);
      if (!file) return null;
      const button = document.createElement("button");
      button.type = "button";
      button.className = "md-time";
      button.title = `Play ${file.name} from here`;
      const time = document.createElement("span");
      time.textContent = clock.replace("-", "–");
      const label = document.createElement("span");
      label.className = "md-label";
      label.textContent = file.label;
      button.append(time, " ", label);
      button.addEventListener("click", () => {
        if (!playback.playFrom(ref)) showToast(`Nothing on this page can play ${file.name}.`);
      });
      return button;
    }

    element.replaceChildren(renderMarkdown(body, { timestamp, copy }));
  }

  async function copy(code: string, button: HTMLButtonElement) {
    try {
      await navigator.clipboard.writeText(code);
      button.textContent = "Copied";
      setTimeout(() => (button.textContent = "Copy"), 2000);
    } catch {
      showToast("Could not copy. Select the text and copy it yourself.", { tone: "error" });
    }
  }
</script>

<div class="markdown" {@attach show}></div>

<style>
  .markdown {
    min-width: 0;
    line-height: 1.55;
    overflow-wrap: anywhere;

    :global {
      > * {
        margin-block: 0 0.75rem;
      }
      > :last-child {
        margin-bottom: 0;
      }

      h1, h2, h3, h4, h5, h6 {
        font-weight: 600;
        line-height: 1.3;
      }
      > :is(h1, h2, h3, h4, h5, h6):not(:first-child) {
        margin-top: 1.25rem;
      }
      h1 { font-size: 1.25rem; }
      h2 { font-size: 1.125rem; }
      h3 { font-size: 1rem; }

      a {
        color: var(--color-accent);
        text-decoration: underline;
        text-underline-offset: 2px;
      }

      ul, ol { padding-left: 1.75rem; }
      ul { list-style: disc; }
      ol { list-style: decimal; }
      li + li { margin-top: 0.2rem; }
      li > p { margin-bottom: 0.5rem; }
      .md-task {
        list-style: none;
        margin-left: -1.25rem;
      }

      blockquote {
        border-left: 3px solid var(--color-line);
        padding-left: 0.75rem;
        color: var(--color-muted);
      }
      blockquote > * + * { margin-top: 0.5rem; }
      hr { border-color: var(--color-line); }

      code {
        font-family: var(--font-mono);
        font-size: 0.9em;
      }
      :not(pre) > code {
        border-radius: 4px;
        background: var(--color-hover);
        padding: 0.1em 0.35em;
      }
      pre {
        overflow-x: auto;
        border: 1px solid var(--color-line);
        border-radius: 6px;
        background: var(--color-surface);
        padding: 0.6rem 4.5rem 0.6rem 0.75rem;
        overflow-wrap: normal;
      }
      li .md-code, blockquote .md-code { margin-block: 0.5rem; }
      .md-code { position: relative; }
      .md-copy {
        position: absolute;
        top: 0.35rem;
        right: 0.35rem;
        border: 1px solid var(--color-control);
        border-radius: 5px;
        background: var(--color-canvas);
        padding: 0.1rem 0.5rem;
        font-size: 0.75rem;
      }
      .md-copy:hover { background: var(--color-hover); }

      .md-table { overflow-x: auto; }
      table { overflow-wrap: normal; }
      th, td {
        border: 1px solid var(--color-line);
        padding: 0.3rem 0.65rem;
      }
      th {
        background: var(--color-surface);
        font-weight: 600;
      }

      img {
        display: inline-block;
        max-height: 24rem;
        border-radius: 4px;
      }

      .md-time {
        display: inline-flex;
        max-width: 100%;
        align-items: baseline;
        gap: 0.35rem;
        border-radius: 5px;
        background: var(--color-accent-soft);
        padding: 0 0.4rem;
        color: var(--color-accent);
        font-variant-numeric: tabular-nums;
        vertical-align: bottom;
      }
      .md-time:hover { text-decoration: underline; }
      .md-label {
        max-width: 16rem;
        overflow: hidden;
        text-overflow: ellipsis;
        white-space: nowrap;
        font-size: 0.75rem;
      }
    }
  }
</style>
