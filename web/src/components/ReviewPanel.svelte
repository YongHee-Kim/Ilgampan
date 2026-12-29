<script lang="ts">
  // The answer to a review: checklist, comment and verdict. If the review is over before the answer is posted,
  // the panel stays as it is, and offers to move the text instead.
  import { tick } from "svelte";
  import { ApiError, postVerdict } from "../lib/api";
  import { drafts, type Draft } from "../lib/drafts.svelte";
  import { showToast } from "../lib/toast.svelte";
  import type { Attachment, Comment, IssueDetail, NewVerdict } from "../lib/types";
  import CommentComposerFields from "./CommentComposerFields.svelte";
  import { buttonClass, linkButtonClass } from "./IssueListShared";
  import { answerAsText } from "./ReviewPanelMoves";
  import ReviewPanelItem from "./ReviewPanelItem.svelte";

  interface Props {
    issue: IssueDetail;
    review: Comment;
    reviewNumber: number;
    /** The unposted answer to this review. Must not change. */
    draft: Draft;
    /** False once this review can't be answered any more. */
    waiting: boolean;
    /** Of this review. */
    attachments: Attachment[];
    onChanged: (updated?: IssueDetail) => void;
  }
  let { issue, review, reviewNumber, draft, waiting, attachments, onChanged }: Props = $props();

  type Choice = NewVerdict["verdict"];
  const DONE: Record<Choice, string> = {
    green: "Approved. The issue is closed.",
    amber: "Approved with follow-ups. The agent takes it from here.",
    red: "Changes requested. The agent takes it from here.",
  };

  const uid = $props.id();
  let error = $state("");
  /** The server refused the answer, and the page may not know why yet. */
  let refused = $state("");
  let askedForText = $state(false);
  let discarding = $state(false);

  const answers = $derived(review.checklist.map((item) => ({ id: item.id, ...draft.answer(item.id) })));
  const checked = $derived(answers.filter((a) => a.mark).length);
  const failed = $derived(answers.filter((a) => a.mark === "fail").length);
  const concerns = $derived(
    [checked < answers.length && `${answers.length - checked} not checked`, failed > 0 && `${failed} failed`]
      .filter(Boolean)
      .join(", "),
  );
  const explained = $derived(draft.text.trim() !== "" || answers.some((a) => a.note.trim()));
  const uploading = $derived(draft.uploads.length > 0);

  // While posting, news of the user's own verdict may arrive before the reply.
  const over = $derived((!waiting && !draft.busy) || refused !== "");
  const reviews = $derived(issue.comments.filter((c) => c.kind === "review_request"));
  const newer = $derived(reviews.at(-1)!.id === review.id ? undefined : reviews.at(-1));
  const reason = $derived.by(() => {
    if (issue.comments.some((c) => c.review_id === review.id)) return "This review has been answered already, perhaps in another tab.";
    if (newer) return `Review ${reviews.length} has arrived, so this one can't be answered any more.`;
    return waiting ? refused : "This issue is no longer in review.";
  });

  async function post(verdict: Choice) {
    if (draft.busy || uploading) return;
    if (verdict !== "green" && !explained) {
      askedForText = true;
      focusField(draft);
      return;
    }
    const content = draft.snapshot;
    draft.busy = true;
    error = "";
    try {
      const updated = await postVerdict(issue.id, {
        review_id: review.id,
        verdict,
        body: content.text,
        items: answers.filter((a) => a.mark || a.note.trim()),
        attachment_ids: content.files.map((f) => f.id),
      });
      draft.posted(content);
      showToast(DONE[verdict]);
      onChanged(updated);
      await tick();
      document.querySelector<HTMLElement>(`[data-comment-id="${updated.comments.at(-1)?.id}"]`)?.focus();
    } catch (err) {
      const status = err instanceof ApiError ? err.status : -1;
      const message = err instanceof ApiError ? err.message : "The verdict couldn't be posted.";
      if (status === 409) {
        refused = message;
        onChanged();
      } else if (status === 400 && (await draft.checkFiles(true))) {
        error = "Not posted, because a file is missing. Check your answer and post it again.";
      } else {
        error = `${message} Your answer is still here.`;
        // The server may have saved it although the reply was lost.
        if (status <= 0) onChanged();
      }
    } finally {
      draft.busy = false;
    }
  }

  function moveTo(target: Draft, withMarks: boolean) {
    const content = draft.snapshot;
    target.append(answerAsText(content, review.checklist, reviewNumber, withMarks), content.files);
    draft.posted(content);
    focusField(target);
  }

  function focusField(target: Draft) {
    void tick().then(() => document.querySelector<HTMLElement>(`[data-draft="${target.key}"]`)?.focus());
  }

  const hasWords = $derived(explained || draft.files.length > 0);
</script>

<section class="flex flex-col gap-3" aria-label="Your answer to review {reviewNumber}">
  {#if review.checklist.length}
    <div>
      <div class="mb-1 flex flex-wrap items-baseline gap-x-3">
        <h3 class="font-semibold">Checklist</h3>
        <span class="text-xs text-muted" role="status">{checked} of {answers.length} checked</span>
      </div>
      <ol class="divide-y divide-line rounded-md border border-line">
        {#each review.checklist as item (item.id)}
          <ReviewPanelItem {item} {draft} {attachments} issueAttachments={issue.attachments} />
        {/each}
      </ol>
    </div>
  {/if}

  <CommentComposerFields {draft} label="Comment on review {reviewNumber}" placeholder="What did you notice? What should change?" />

  {#if error}<p class="text-fail" role="alert">{error}</p>{/if}

  {#if over}
    <!-- Sticky, so that it is seen at once from anywhere in a long checklist. -->
    <div class="sticky bottom-2 z-10 rounded-md border border-status-review bg-status-review-soft px-3 py-2">
      <p role="alert"><strong class="font-semibold">Not posted.</strong> {reason}</p>
      {#if !draft.empty}
        <p class="text-xs">
          Your answer is still here.
          {#if checked}Marks belong to one review. In a comment they become text, and in another review they are left out.{/if}
        </p>
      {/if}
      <div class="mt-2 flex flex-wrap items-center gap-2">
        {#if discarding && !draft.empty}
          <span>Delete this answer?</span>
          <button type="button" class={[buttonClass, "bg-canvas py-1"]} onclick={() => draft.posted(draft.snapshot)}>Delete</button>
          <button type="button" class={linkButtonClass} onclick={() => (discarding = false)}>Keep</button>
        {:else}
          {#if newer && issue.status === "review" && hasWords}
            <button
              type="button"
              class={[buttonClass, "bg-canvas py-1"]}
              disabled={uploading}
              onclick={() => moveTo(drafts.verdict(issue.id, newer.id), false)}>Move to review {reviews.length}</button
            >
          {/if}
          {#if !draft.empty}
            <button
              type="button"
              class={[buttonClass, "bg-canvas py-1"]}
              disabled={uploading}
              onclick={() => moveTo(drafts.comment(issue.id), true)}>Move to a comment</button
            >
          {/if}
          <button
            type="button"
            class={linkButtonClass}
            onclick={() => (draft.empty ? draft.posted(draft.snapshot) : (discarding = true))}
          >
            {draft.empty ? "Close" : "Delete"}
          </button>
        {/if}
      </div>
    </div>
  {:else}
    <div class="@container" role="group" aria-label="Verdict">
      <div class="grid gap-x-3 gap-y-3 @xl:grid-cols-3">
        <div>
          <button
            type="button"
            class="w-full rounded-md border border-verdict-green bg-verdict-green px-3 py-1.5 font-medium text-on-solid disabled:opacity-50"
            aria-describedby="{uid}-green"
            disabled={draft.busy || uploading}
            onclick={() => post("green")}>Approve</button
          >
          <p class="mt-1 text-xs text-muted" id="{uid}-green">
            Closes the issue.
            {#if concerns}<span class="font-medium text-verdict-amber">Note: {concerns}.</span>{/if}
          </p>
        </div>
        <div>
          <button
            type="button"
            class="w-full rounded-md border border-verdict-amber px-3 py-1.5 font-medium text-verdict-amber hover:bg-verdict-amber-soft disabled:opacity-50"
            aria-describedby="{uid}-amber"
            disabled={draft.busy || uploading}
            onclick={() => post("amber")}>Approve with follow-ups</button
          >
          <p class="mt-1 text-xs text-muted" id="{uid}-amber">
            The agent makes new issues, then closes this one.
            {#if !explained}Needs a comment or a note.{/if}
          </p>
        </div>
        <div>
          <button
            type="button"
            class="w-full rounded-md border border-verdict-red px-3 py-1.5 font-medium text-verdict-red hover:bg-verdict-red-soft disabled:opacity-50"
            aria-describedby="{uid}-red"
            disabled={draft.busy || uploading}
            onclick={() => post("red")}>Request changes</button
          >
          <p class="mt-1 text-xs text-muted" id="{uid}-red">
            The agent works on it again.
            {#if !explained}Needs a comment or a note.{/if}
          </p>
        </div>
      </div>
      {#if askedForText && !explained}
        <p class="mt-2 text-fail" role="alert">
          First write what should change, in the comment{#if review.checklist.length}{" "}or in a note{/if}.
        </p>
      {/if}
    </div>
  {/if}
</section>
