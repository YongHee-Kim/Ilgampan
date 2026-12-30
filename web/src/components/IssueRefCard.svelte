<script lang="ts">
  import type { IssueRef } from "../lib/types";
  import IssueListBadge from "./IssueListBadge.svelte";
  import IssueListLabel from "./IssueListLabel.svelte";
  import { authorName } from "./IssueListShared";
  import IssueListTime from "./IssueListTime.svelte";

  interface Props {
    ref: IssueRef;
    anchor: HTMLElement;
    id?: string;
    onEnter?: () => void;
    onLeave?: (event: MouseEvent | FocusEvent) => void;
  }
  let { ref, anchor, id, onEnter, onLeave }: Props = $props();

  let card = $state<HTMLDivElement>();
  let pos = $state({ top: 0, left: 0 });

  function place() {
    if (!card || !anchor.isConnected) return;
    const margin = 8;
    const gap = 6;
    const a = anchor.getBoundingClientRect();
    const width = card.offsetWidth || 320;
    const height = card.offsetHeight || 160;
    const vw = window.innerWidth || 1024;
    const vh = window.innerHeight || 768;

    let left = a.left;
    if (left + width > vw - margin) left = vw - width - margin;
    if (left < margin) left = margin;

    let top = a.bottom + gap;
    if (top + height > vh - margin && a.top - gap - height >= margin) {
      top = a.top - gap - height;
    } else if (top + height > vh - margin) {
      top = Math.max(margin, vh - height - margin);
    }

    pos = { top, left };
  }

  $effect(() => {
    void ref;
    void anchor;
    void card;
    place();
    window.addEventListener("scroll", place, true);
    window.addEventListener("resize", place);
    return () => {
      window.removeEventListener("scroll", place, true);
      window.removeEventListener("resize", place);
    };
  });
</script>

<div
  {id}
  bind:this={card}
  role="tooltip"
  aria-label={`Issue #${ref.number}: ${ref.title}`}
  class="fixed z-40 w-80 max-w-[calc(100vw-1rem)] rounded-md border border-line bg-canvas p-3 text-left text-sm shadow-lg"
  style="top: {pos.top}px; left: {pos.left}px;"
  onmouseenter={onEnter}
  onmouseover={onEnter}
  onfocus={onEnter}
  onmouseleave={onLeave}
  onmouseout={(event) => {
    if (!event.currentTarget.contains(event.relatedTarget as Node | null)) onLeave?.(event);
  }}
  onblur={(event) => {
    if (!event.currentTarget.contains(event.relatedTarget as Node | null)) onLeave?.(event);
  }}
>
  <div class="mb-1 flex items-center gap-2 text-xs text-muted">
    <span class="truncate font-mono">{ref.project_slug}</span>
    <span class="font-mono">#{ref.number}</span>
    <span class="ml-auto shrink-0"><IssueListBadge status={ref.status} /></span>
  </div>
  <p class="font-semibold break-words text-ink">{ref.title}</p>
  {#if ref.excerpt}
    <p class="mt-1 line-clamp-3 text-xs break-words text-muted">{ref.excerpt}</p>
  {/if}
  {#if ref.labels.length}
    <div class="mt-2 flex flex-wrap gap-1">
      {#each ref.labels as label (label.name)}
        <IssueListLabel {label} link={false} />
      {/each}
    </div>
  {/if}
  <p class="mt-2 text-xs text-muted">
    Opened by {authorName(ref)}
    <IssueListTime iso={ref.created_at} />
  </p>
</div>
