<script lang="ts">
  import { untrack } from "svelte";
  import { editComment } from "../lib/api";
  import { drafts } from "../lib/drafts.svelte";
  import { issueHref } from "../lib/router.svelte";
  import { showToast } from "../lib/toast.svelte";
  import type { Attachment, Comment, IssueDetail } from "../lib/types";
  import Attachments from "./Attachments.svelte";
  import Checklist from "./Checklist.svelte";
  import IssueDetailField from "./IssueDetailField.svelte";
  import IssueListBadge from "./IssueListBadge.svelte";
  import { authorName, fullTime, linkButtonClass } from "./IssueListShared";
  import IssueListTime from "./IssueListTime.svelte";
  import MarkdownView from "./MarkdownView.svelte";
  import ReviewPanel from "./ReviewPanel.svelte";

  interface Props {
    issue: IssueDetail;
    comment: Comment;
    /** Which review this is, or which one it answers. 0 for a note. */
    reviewNumber: number;
    /** The review that waits for a verdict now. */
    waiting: boolean;
    attachments: Attachment[];
    /** After a verdict, with the new issue. Without one, the issue is fetched again. */
    onChanged: (updated?: IssueDetail) => void;
    /** Gets the Markdown to quote. No such button without it. */
    onQuote?: (text: string) => void;
  }
  let { issue, comment, reviewNumber, waiting, attachments, onChanged, onQuote }: Props = $props();

  const isReview = $derived(comment.kind === "review_request");
  const draft = untrack(() => (isReview ? drafts.verdict(issue.id, comment.id) : null));
  // An unposted answer stays on the page when its review is over, so that the user can still use the text.
  const answering = $derived(draft !== null && (waiting || draft.started || draft.busy || draft.uploads.length > 0));
  /** Shown beside the checklist instead. */
  const checkedSets = $derived(answering ? comment.checklist.flatMap((item) => item.sets) : []);

  // The board refuses to change an agent's comments, and verdicts.
  const editable = $derived(comment.author === "human" && comment.verdict === "");
  const hasFiles = $derived(issue.attachments.some((a) => a.comment_id === comment.id));
  let field = $state<IssueDetailField>();
  let editing = $state(false);

  async function save(body: string, files?: number[]) {
    await editComment(comment.id, { body, attachment_ids: files });
    onChanged();
  }

  async function copyLink() {
    const href = issueHref(issue.project_slug, issue.number, comment.id);
    try {
      await navigator.clipboard.writeText(`${location.origin}${location.pathname}${href}`);
      showToast("Link copied.");
    } catch {
      showToast("Could not copy. Open the comment's link here, and copy it from the address bar.", { tone: "error", href });
    }
  }

  const FRAME = {
    green: "border-verdict-green",
    amber: "border-verdict-amber",
    red: "border-verdict-red",
  };
  const HEADER = {
    green: "bg-verdict-green-soft",
    amber: "bg-verdict-amber-soft",
    red: "bg-verdict-red-soft",
  };
</script>

<article
  class={[
    "rounded-md border",
    comment.kind === "review_request" && "border-l-4 border-status-review",
    comment.verdict ? ["border-l-4", FRAME[comment.verdict]] : comment.kind === "note" && "border-line",
  ]}
>
  <header
    class={[
      "flex flex-wrap items-center gap-x-2 gap-y-1 rounded-t-md px-3 py-1.5",
      comment.kind === "review_request" && "bg-status-review-soft",
      comment.verdict ? HEADER[comment.verdict] : comment.kind === "note" && "border-b border-line bg-surface",
    ]}
  >
    {#if comment.kind === "review_request"}
      <h2 class="font-semibold">Review {reviewNumber}</h2>
      {#if waiting}<span class="text-xs font-medium text-status-review">Waiting for you</span>{/if}
    {:else if comment.verdict}
      <h2 class="font-semibold">Feedback on review {reviewNumber}</h2>
      <IssueListBadge verdict={comment.verdict} />
    {/if}
    <span class="text-xs">
      <span class="font-medium">{authorName(comment)}</span>
      <span class="text-muted">
        <IssueListTime iso={comment.created_at} />
        {#if comment.edited_at}<span aria-hidden="true">·</span> <span title={fullTime(comment.edited_at)}>edited</span>{/if}
      </span>
    </span>
    <span class="ml-auto flex flex-wrap gap-x-3 text-xs">
      {#if editable}
        <button
          type="button"
          class={linkButtonClass}
          aria-label="Edit comment"
          disabled={editing}
          onclick={(event) => field?.edit(event.currentTarget)}>Edit</button
        >
      {/if}
      {#if onQuote && comment.body}
        <button type="button" class={linkButtonClass} onclick={() => onQuote(comment.body)}>Quote reply</button>
      {/if}
      <button type="button" class={linkButtonClass} onclick={copyLink}>Copy link</button>
    </span>
  </header>
  <div class="flex flex-col gap-3 px-3 py-2">
    {#snippet text()}
      {#if comment.body}
        <MarkdownView
          text={comment.body}
          attachments={issue.attachments}
          projectId={issue.project_id}
          projectSlug={issue.project_slug}
        />
      {/if}
    {/snippet}
    {#if editable}
      <IssueDetailField
        bind:this={field}
        bind:editing
        name="comment"
        value={comment.body}
        multiline
        button={false}
        issueId={issue.id}
        projectId={issue.project_id}
        projectSlug={issue.project_slug}
        attachments={issue.attachments}
        required={!hasFiles}
        {save}
        children={text}
      />
    {:else}
      {@render text()}
    {/if}
    {#if attachments.length}<Attachments {attachments} withoutSets={checkedSets} />{/if}
    {#if draft && answering}
      <ReviewPanel {issue} review={comment} {reviewNumber} {draft} {waiting} {attachments} {onChanged} />
    {:else if comment.checklist.length}
      <Checklist
        items={comment.checklist}
        attachments={issue.attachments}
        projectId={issue.project_id}
        projectSlug={issue.project_slug}
      />
    {/if}
    {#if !comment.body && !attachments.length && !isReview && !editing}<p class="text-muted">No text.</p>{/if}
  </div>
</article>
