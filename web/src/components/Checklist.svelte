<script lang="ts">
  // The checklist of a finished review, with the marks and notes it got. ReviewPanel shows the one to fill in.
  import type { Attachment, ChecklistItem } from "../lib/types";
  import ChecklistMark from "./ChecklistMark.svelte";
  import MarkdownView from "./MarkdownView.svelte";

  interface Props {
    items: ChecklistItem[];
    /** Of the whole issue, for timestamps. */
    attachments: Attachment[];
    /** The project that `#42` in the texts belongs to. */
    projectId: number;
    projectSlug: string;
  }
  let { items, attachments, projectId, projectSlug }: Props = $props();

  const TEXT = { pass: "Pass", fail: "Fail", "": "Not checked" };
  const TONE = { pass: "text-pass", fail: "text-fail", "": "text-muted" };
</script>

<ol class="divide-y divide-line rounded-md border border-line" aria-label="Checklist">
  {#each items as item (item.id)}
    <li class="flex flex-wrap gap-x-3 px-3 py-2.5">
      <span class={["w-22 shrink-0 font-medium", TONE[item.mark]]}>
        {#if item.mark}<ChecklistMark mark={item.mark} />{/if}
        {TEXT[item.mark]}
      </span>
      <div class="flex min-w-48 flex-1 gap-2">
        <span class="text-muted">{item.position}.</span>
        <div class="min-w-0 flex-1">
          <MarkdownView text={item.text} {attachments} {projectId} {projectSlug} />
          {#if item.note}
            <div class="mt-1 border-l-2 border-control pl-2" role="group" aria-label="Note">
              <MarkdownView text={item.note} {attachments} {projectId} {projectSlug} />
            </div>
          {/if}
        </div>
      </div>
    </li>
  {/each}
</ol>
