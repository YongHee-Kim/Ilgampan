<script lang="ts" module>
  export interface RefTrigger {
    from: number;
    to: number;
    query: string;
  }

  const FENCE = /^[ \t>]*(`{3,}|~{3,})/;
  const BEFORE_HASH = /^[\s([{,;:"'/–—-]$/;

  /** Finds a `#` issue-reference trigger ending at the collapsed cursor, or null if not in one. */
  export function findRefTrigger(text: string, start: number, end: number): RefTrigger | null {
    if (start !== end || start <= 0) return null;
    const lineStart = text.lastIndexOf("\n", start - 1) + 1;
    const before = text.slice(lineStart, start);

    // Don't suggest inside fenced code blocks or inline code spans.
    if (inFencedCode(text.slice(0, lineStart))) return null;
    if (countBackticks(before) % 2 === 1) return null;

    const localHash = before.lastIndexOf("#");
    if (localHash < 0) return null;

    const from = lineStart + localHash;
    if (from > 0 && !BEFORE_HASH.test(text[from - 1])) return null;

    const query = text.slice(from + 1, start);
    if (/[\s#]/.test(query)) return null;

    return { from, to: start, query };
  }

  function inFencedCode(before: string): boolean {
    let open = "";
    for (const line of before.split("\n")) {
      const fence = FENCE.exec(line)?.[1];
      if (!fence) continue;
      if (!open) open = fence;
      else if (fence[0] === open[0] && fence.length >= open.length) open = "";
    }
    return open !== "";
  }

  function countBackticks(segment: string): number {
    let count = 0;
    for (let i = 0; i < segment.length; i++) {
      if (segment[i] === "`" && segment[i - 1] !== "\\") count++;
    }
    return count;
  }
</script>

<script lang="ts">
  import { searchRefs } from "../lib/refs.svelte";
  import type { IssueRef } from "../lib/types";
  import IssueListBadge from "./IssueListBadge.svelte";
  import type { EditorCursor } from "./MarkdownEditor.svelte";
  import type { Edit } from "./MarkdownEditorEdits";

  interface Props {
    /** Only its issues are suggested, because `#42` always means one of the same project. Nothing is without it. */
    projectId?: number;
    onSelect: (change: Edit) => void;
    debounceMs?: number;
  }
  let { projectId, onSelect, debounceMs = 120 }: Props = $props();

  const MAX_ITEMS = 8;

  let open = $state(false);
  let items = $state.raw<IssueRef[]>([]);
  let activeIndex = $state(0);

  let currentTrigger: (RefTrigger & { text: string; start: number }) | null = null;
  let dismissed: { text: string; start: number } | null = null;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let abort: AbortController | null = null;

  function cancelPending() {
    if (timer !== undefined) {
      clearTimeout(timer);
      timer = undefined;
    }
    abort?.abort();
    abort = null;
  }

  export function dismiss(remember = false) {
    cancelPending();
    if (remember && currentTrigger) {
      dismissed = { text: currentTrigger.text, start: currentTrigger.start };
    }
    open = false;
    items = [];
    activeIndex = 0;
    currentTrigger = null;
  }

  export function handleCursor(cursor: EditorCursor) {
    if (cursor.composing || projectId === undefined) {
      dismiss();
      return;
    }
    const found = findRefTrigger(cursor.text, cursor.start, cursor.end);
    if (!found) {
      dismissed = null;
      dismiss();
      return;
    }
    if (dismissed && dismissed.text === cursor.text && dismissed.start === cursor.start) {
      return;
    }
    dismissed = null;

    const sameQuery =
      currentTrigger !== null &&
      currentTrigger.from === found.from &&
      currentTrigger.query === found.query &&
      open;

    currentTrigger = { ...found, text: cursor.text, start: cursor.start };
    if (sameQuery) return;

    cancelPending();
    const { query } = found;
    const pid = projectId;

    timer = setTimeout(() => {
      timer = undefined;
      const controller = new AbortController();
      abort = controller;
      searchRefs(query, pid, controller.signal).then(
        (results) => {
          if (controller.signal.aborted || abort !== controller) return;
          items = results.slice(0, MAX_ITEMS);
          activeIndex = 0;
          open = items.length > 0;
        },
        () => {
          if (controller.signal.aborted || abort !== controller) return;
          items = [];
          open = false;
        },
      );
    }, debounceMs);
  }

  export function handleKey(event: KeyboardEvent) {
    if (!open || event.isComposing) return;
    if (event.key === "Escape") {
      event.preventDefault();
      dismiss(true);
      return;
    }
    if (!items.length) return;
    if (event.key === "ArrowDown") {
      event.preventDefault();
      activeIndex = (activeIndex + 1) % items.length;
    } else if (event.key === "ArrowUp") {
      event.preventDefault();
      activeIndex = (activeIndex - 1 + items.length) % items.length;
    } else if ((event.key === "Enter" || event.key === "Tab") && !event.ctrlKey && !event.metaKey && !event.altKey) {
      event.preventDefault();
      choose(items[activeIndex]);
    }
  }

  function choose(item: IssueRef) {
    if (!currentTrigger) return;
    const { from, to, text } = currentTrigger;
    const insert = `#${item.number}`;
    const nextPos = from + insert.length;
    const nextText = text.slice(0, from) + insert + text.slice(to);
    dismissed = { text: nextText, start: nextPos };
    dismiss();
    onSelect({ from, to, insert, start: nextPos, end: nextPos });
  }

  $effect(() => () => cancelPending());
</script>

{#if open && items.length}
  <ul
    role="listbox"
    aria-label="Issue suggestions"
    class="absolute top-[calc(100%+0.25rem)] left-2 z-20 max-h-64 w-[min(32rem,calc(100%-1rem))] overflow-y-auto rounded-md border border-line bg-canvas py-1 shadow-lg"
  >
    {#each items as item, i (item.id)}
      <li role="presentation">
        <button
          type="button"
          role="option"
          aria-selected={i === activeIndex}
          class={[
            "flex w-full items-center gap-2 px-2.5 py-1.5 text-left text-sm",
            i === activeIndex ? "bg-accent-soft text-ink" : "hover:bg-hover",
          ]}
          onmousedown={(event) => event.preventDefault()}
          onmouseenter={() => (activeIndex = i)}
          onclick={() => choose(item)}
        >
          <span class="shrink-0 font-mono text-xs text-muted">#{item.number}</span>
          <span class="shrink-0"><IssueListBadge status={item.status} /></span>
          <span class="min-w-0 flex-1 truncate font-medium text-ink">{item.title}</span>
          <span class="shrink-0 font-mono text-xs text-muted">{item.project_slug}</span>
        </button>
      </li>
    {/each}
  </ul>
{/if}
