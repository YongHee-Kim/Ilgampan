<script lang="ts">
  import { untrack } from "svelte";
  import { addComment, ApiError } from "../lib/api";
  import { drafts } from "../lib/drafts.svelte";
  import type { Attachment, Comment } from "../lib/types";
  import CommentComposerFields from "./CommentComposerFields.svelte";
  import { primaryClass } from "./IssueListShared";

  interface Props {
    /** Must not change during the life of this component. */
    issueId: number;
    /** A review is waiting, and this box doesn't answer it. */
    inReview?: boolean;
    /** Of the whole issue, for the preview. */
    attachments?: readonly Attachment[];
    onPosted: (comment: Comment) => void;
  }
  let { issueId, inReview = false, attachments = [], onPosted }: Props = $props();

  const draft = untrack(() => drafts.comment(issueId));
  let error = $state("");
  const canPost = $derived(!draft.uploads.length && !draft.busy && !draft.empty);

  async function post() {
    if (!canPost) return;
    const content = draft.snapshot;
    draft.busy = true;
    error = "";
    try {
      const comment = await addComment(issueId, { body: content.text, attachment_ids: content.files.map((f) => f.id) });
      draft.posted(content);
      onPosted(comment);
    } catch (err) {
      error = err instanceof ApiError ? err.message : "The comment couldn't be posted.";
      if (err instanceof ApiError && err.status === 400 && (await draft.checkFiles(true))) {
        error = "Not posted, because a file is missing. Check the comment and post it again.";
      }
    } finally {
      draft.busy = false;
    }
  }
</script>

<form
  class="flex flex-col gap-2"
  aria-label="Add a comment"
  onsubmit={(event) => {
    event.preventDefault();
    void post();
  }}
>
  <CommentComposerFields
    {draft}
    {attachments}
    label="Comment"
    placeholder={inReview ? "Add a comment without a verdict" : "Add a comment"}
    onSubmit={post}
  />
  {#if error}<p class="text-fail" role="alert">{error}</p>{/if}
  <div class="flex items-center justify-end gap-3">
    <span class="text-xs text-muted">Ctrl+Enter</span>
    <button class={primaryClass} disabled={!canPost}>{draft.busy ? "Posting…" : "Comment"}</button>
  </div>
</form>
