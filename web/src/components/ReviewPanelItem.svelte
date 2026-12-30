<script lang="ts">
  // One check to answer: its text, the sets to compare, Pass or Fail, and a note.
  import { onDestroy } from "svelte";
  import type { Draft } from "../lib/drafts.svelte";
  import { playback } from "../lib/playback.svelte";
  import type { Attachment, ChecklistItem } from "../lib/types";
  import Attachments from "./Attachments.svelte";
  import ChecklistMark from "./ChecklistMark.svelte";
  import { insertAtCursor, isVisit } from "./MarkdownEditorField";
  import MarkdownView from "./MarkdownView.svelte";

  interface Props {
    item: ChecklistItem;
    draft: Draft;
    /** Of this review. */
    attachments: Attachment[];
    /** Of the whole issue, for timestamps. */
    issueAttachments: Attachment[];
    /** The project that `#42` in the text belongs to. */
    projectId: number;
    projectSlug: string;
  }
  let { item, draft, attachments, issueAttachments, projectId, projectSlug }: Props = $props();

  const MARKS = [
    { mark: "pass", text: "Pass", pressed: "border-pass bg-pass text-on-solid" },
    { mark: "fail", text: "Fail", pressed: "border-fail bg-fail text-on-solid" },
  ] as const;

  const answer = $derived(draft.answer(item.id));
  let note: HTMLTextAreaElement;

  // Registered at the first use, so that until then timestamps go to the comment field.
  let field: ReturnType<typeof playback.registerField> | undefined;
  function useNote() {
    if (isVisit()) return;
    field ??= playback.registerField((text) => {
      if (!draft.busy) insertAtCursor(note, text);
    });
    field.use();
  }
  onDestroy(() => field?.remove());

  function toggle(event: MouseEvent & { currentTarget: HTMLElement }, mark: "pass" | "fail") {
    // After a mouse click, Space should pause the sound, and not press this button again.
    if (event.detail) event.currentTarget.blur();
    if (!draft.busy) draft.setAnswer(item.id, { mark: answer.mark === mark ? "" : mark });
  }
</script>

<li class="rounded-md border border-line">
  <div class="flex gap-2 rounded-t-md border-b border-line bg-surface px-3 py-1.5 font-semibold">
    <span class="text-muted">{item.position}.</span>
    <div class="min-w-0 flex-1">
      <MarkdownView text={item.text} attachments={issueAttachments} {projectId} {projectSlug} />
    </div>
  </div>
  {#if item.sets.length}
    <div class="px-3 pt-2"><Attachments {attachments} sets={item.sets} /></div>
  {/if}
  <div class="flex flex-wrap items-start gap-2 px-3 py-2" role="group" aria-label="Check {item.position}">
    {#each MARKS as { mark, text, pressed } (mark)}
      <button
        type="button"
        class={[
          "rounded-md border px-2.5 py-1 font-medium",
          answer.mark === mark ? pressed : "border-control hover:bg-hover",
        ]}
        aria-pressed={answer.mark === mark}
        onclick={(event) => toggle(event, mark)}
      >
        <ChecklistMark {mark} />
        {text}
      </button>
    {/each}
    <textarea
      class="field-sizing-content min-h-[1.875rem] min-w-52 flex-1 resize-y rounded-md border border-control bg-canvas px-2 py-1"
      rows="1"
      aria-label="Note on check {item.position}"
      placeholder="Note"
      readonly={draft.busy}
      bind:this={note}
      bind:value={() => answer.note, (value) => draft.setAnswer(item.id, { note: value })}
      onfocus={useNote}
    ></textarea>
  </div>
</li>
