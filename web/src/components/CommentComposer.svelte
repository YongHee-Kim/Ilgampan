<script lang="ts">
  import { tick, untrack } from "svelte";
  import { addComment, ApiError } from "../lib/api";
  import { drafts } from "../lib/drafts.svelte";
  import type { Attachment, Comment, Status } from "../lib/types";
  import CommentComposerFields from "./CommentComposerFields.svelte";
  import { buttonClass, primaryClass } from "./IssueListShared";
  import { applyEdit } from "./MarkdownEditorField";

  interface Props {
    /** Must not change during the life of this component. */
    issueId: number;
    /** The project that `#42` in the text belongs to. */
    projectId?: number;
    projectSlug?: string;
    /** A review is waiting, and this box doesn't answer it. */
    inReview?: boolean;
    /** Of the whole issue, for the preview. */
    attachments?: readonly Attachment[];
    onPosted: (comment: Comment) => void;
    /** With `onStatusChange`, a second button closes or reopens the issue. */
    status?: Status;
    /** Saves the new status. It rejects if that fails. */
    onStatusChange?: (next: Status) => Promise<void>;
  }
  let {
    issueId,
    projectId,
    projectSlug,
    inReview = false,
    attachments = [],
    onPosted,
    status,
    onStatusChange,
  }: Props = $props();

  const draft = untrack(() => drafts.comment(issueId));
  let form: HTMLFormElement;
  let statusButton = $state<HTMLButtonElement>();
  let error = $state("");
  /** The status that the second button is changing to. */
  let pending = $state<Status | "">("");
  const ready = $derived(!draft.uploads.length && !draft.busy && !pending);
  const canPost = $derived(ready && !draft.empty);
  const statusText = $derived.by(() => {
    if (pending) return pending === "closed" ? "Closing…" : "Reopening…";
    const withComment = !draft.empty || draft.uploads.length > 0;
    if (status === "closed") return withComment ? "Reopen with comment" : "Reopen";
    return withComment ? "Close with comment" : "Close issue";
  });

  /** Adds text as a quote after what is there already, and leaves the cursor below it. */
  export function quote(text: string) {
    const field = form.querySelector("textarea");
    if (!field || draft.busy || !text.trim()) return;
    const quoted = text
      .trimEnd()
      .split(/\r?\n/)
      .map((line) => (line ? `> ${line}` : ">"))
      .join("\n");
    const { value } = field;
    const from = value.trimEnd().length;
    const insert = `${from ? "\n\n" : ""}${quoted}\n\n`;
    applyEdit(field, { from, to: value.length, insert, start: from + insert.length, end: from + insert.length });
    field.scrollTop = field.scrollHeight;
    form.scrollIntoView({ block: "nearest" });
  }

  async function post() {
    if (canPost) await send();
  }

  /** False if it couldn't be posted. The text and the files are still here then. */
  async function send(): Promise<boolean> {
    const content = draft.snapshot;
    draft.busy = true;
    error = "";
    try {
      const comment = await addComment(issueId, { body: content.text, attachment_ids: content.files.map((f) => f.id) });
      draft.posted(content);
      onPosted(comment);
      return true;
    } catch (err) {
      error = err instanceof ApiError ? err.message : "The comment couldn't be posted.";
      if (err instanceof ApiError && err.status === 400 && (await draft.checkFiles(true))) {
        error = "Not posted, because a file is missing. Check the comment and post it again.";
      }
      return false;
    } finally {
      draft.busy = false;
    }
  }

  async function changeStatus() {
    if (!ready || !onStatusChange) return;
    const commented = !draft.empty;
    const next: Status = status === "closed" ? "open" : "closed";
    pending = next;
    error = "";
    try {
      if (commented && !(await send())) return;
      await onStatusChange(next);
    } catch (err) {
      const reason = err instanceof ApiError ? err.message : `The issue couldn't be ${next === "closed" ? "closed" : "reopened"}.`;
      error = commented ? `The comment was posted, but the status didn't change. ${reason}` : reason;
    } finally {
      pending = "";
      await tick();
      // The browser takes the focus away from a button that is disabled.
      if (document.activeElement === document.body) statusButton?.focus({ preventScroll: true });
    }
  }
</script>

<form
  class="flex flex-col gap-2"
  aria-label="Add a comment"
  bind:this={form}
  onsubmit={(event) => {
    event.preventDefault();
    void post();
  }}
>
  <CommentComposerFields
    {draft}
    {projectId}
    {projectSlug}
    {attachments}
    label="Comment"
    placeholder={inReview ? "Add a comment without a verdict" : "Add a comment"}
    onSubmit={post}
  />
  {#if error}<p class="text-fail" role="alert">{error}</p>{/if}
  <div class="flex flex-wrap items-center justify-end gap-3">
    <span class="text-xs text-muted">Ctrl+Enter</span>
    {#if status && onStatusChange}
      <button type="button" class={buttonClass} disabled={!ready} bind:this={statusButton} onclick={changeStatus}>{statusText}</button>
    {/if}
    <button class={primaryClass} disabled={!canPost}>{draft.busy && !pending ? "Posting…" : "Comment"}</button>
  </div>
</form>
