<script lang="ts">
  import { untrack } from "svelte";
  import { drafts } from "../lib/drafts.svelte";
  import type { Attachment, Comment, IssueDetail } from "../lib/types";
  import Attachments from "./Attachments.svelte";
  import Checklist from "./Checklist.svelte";
  import IssueListBadge from "./IssueListBadge.svelte";
  import { authorName } from "./IssueListShared";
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
  }
  let { issue, comment, reviewNumber, waiting, attachments, onChanged }: Props = $props();

  const isReview = $derived(comment.kind === "review_request");
  const draft = untrack(() => (isReview ? drafts.verdict(issue.id, comment.id) : null));
  // An unposted answer stays on the page when its review is over, so that the user can still use the text.
  const answering = $derived(draft !== null && (waiting || draft.started || draft.busy || draft.uploads.length > 0));
  /** Shown beside the checklist instead. */
  const checkedSets = $derived(answering ? comment.checklist.flatMap((item) => item.sets) : []);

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
    <span class="ml-auto text-xs first:ml-0">
      <span class="font-medium">{authorName(comment)}</span>
      <span class="text-muted"><IssueListTime iso={comment.created_at} /></span>
    </span>
  </header>
  <div class="flex flex-col gap-3 px-3 py-2">
    {#if comment.body}<MarkdownView text={comment.body} attachments={issue.attachments} />{/if}
    {#if attachments.length}<Attachments {attachments} withoutSets={checkedSets} />{/if}
    {#if draft && answering}
      <ReviewPanel {issue} review={comment} {reviewNumber} {draft} {waiting} {attachments} {onChanged} />
    {:else if comment.checklist.length}
      <Checklist items={comment.checklist} attachments={issue.attachments} />
    {/if}
    {#if !comment.body && !attachments.length && !isReview}<p class="text-muted">No text.</p>{/if}
  </div>
</article>
