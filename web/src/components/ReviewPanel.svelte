<script lang="ts">
  // The answer to a review: checklist, comment and verdict. If the review is over before the answer is posted,
  // the panel stays as it is, and offers to move the text instead.
  import { tick } from "svelte";
  import { ApiError, postVerdict } from "../lib/api";
  import { drafts, type Draft } from "../lib/drafts.svelte";
  import { showToast } from "../lib/toast.svelte";
  import type { Attachment, Comment, IssueDetail, NewVerdict } from "../lib/types";
  import ChecklistMark from "./ChecklistMark.svelte";
  import CommentComposerFields from "./CommentComposerFields.svelte";
  import { buttonClass, linkButtonClass, primaryClass } from "./IssueListShared";
  import { answerAsText, CHOICES } from "./ReviewPanelMoves";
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

  const VERDICTS = [
    {
      verdict: "green",
      effect: "Closes the issue.",
      idle: "text-verdict-green hover:bg-verdict-green-soft",
      pressed: "bg-verdict-green text-on-solid",
      border: "border-verdict-green",
    },
    {
      verdict: "amber",
      effect: "The agent makes new issues, then closes this one.",
      idle: "text-verdict-amber hover:bg-verdict-amber-soft",
      pressed: "bg-verdict-amber text-on-solid",
      border: "border-verdict-amber",
    },
    {
      verdict: "red",
      effect: "The agent works on it again.",
      idle: "text-verdict-red hover:bg-verdict-red-soft",
      pressed: "bg-verdict-red text-on-solid",
      border: "border-verdict-red",
    },
  ] as const;

  const uid = $props.id();
  let panel: HTMLElement;
  let error = $state("");
  /** The server refused the answer, and the page may not know why yet. */
  let refused = $state("");
  /** The user tried to post too early, so the reason stands out. */
  let tried = $state(false);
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

  /** Why the answer can't be posted yet. */
  const missing = $derived.by(() => {
    if (draft.uploads.some((u) => u.error)) return "Retry or remove the failed file first.";
    if (uploading) return "Wait for the upload.";
    if (!draft.verdict) return "Choose a verdict first.";
    if (draft.verdict !== "green" && !explained) return "Write a comment or a note first.";
    return "";
  });

  function choose(event: MouseEvent & { currentTarget: HTMLElement }, verdict: Choice) {
    // After a mouse click, Space should pause the sound, and not press this button again.
    if (event.detail) event.currentTarget.blur();
    if (draft.busy) return;
    draft.verdict = draft.verdict === verdict ? "" : verdict;
    tried = false;
    error = "";
  }

  /** The button leads to what is missing. */
  function onPostClick() {
    void post();
    if (!missing || uploading) return;
    if (draft.verdict) focusField(draft);
    else panel.querySelector<HTMLElement>("[data-verdict]")?.focus();
  }

  async function post() {
    const verdict = draft.verdict;
    if (draft.busy || over) return;
    tried = missing !== "";
    if (missing || !verdict) return;
    const content = draft.snapshot;
    draft.busy = true;
    error = "";
    try {
      const updated = await postVerdict(issue.id, {
        review_id: review.id,
        verdict,
        body: content.text,
        items: answers.filter((a, i) => a.mark || a.note.trim() || review.checklist[i]?.mark || review.checklist[i]?.note),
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

  /** For a text field, the browser is content when the cursor is in view, so the bar could cover the rest of it. */
  function onkeyup(event: KeyboardEvent & { currentTarget: HTMLElement }) {
    const field = document.activeElement;
    if (event.key !== "Tab" || !field || !event.currentTarget.contains(field) || field.closest(".review-bar")) return;
    field.scrollIntoView?.({ block: "nearest" }); // jsdom has none
  }

  function focusField(target: Draft) {
    void tick().then(() => document.querySelector<HTMLElement>(`[data-draft="${target.key}"]`)?.focus());
  }

  const hasWords = $derived(explained || draft.files.length > 0);
  const hasChoices = $derived(checked > 0 || draft.verdict !== "");
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions (it only scrolls) -->
<section bind:this={panel} {onkeyup} class="flex flex-col gap-3" aria-label="Your answer to review {reviewNumber}">
  {#if review.checklist.length}
    <div>
      <h3 class="mb-1 font-semibold">Checklist</h3>
      <ol class="mb-2 flex flex-col gap-5">
        {#each review.checklist as item (item.id)}
          <ReviewPanelItem
            {item}
            {draft}
            {attachments}
            issueAttachments={issue.attachments}
            projectId={issue.project_id}
            projectSlug={issue.project_slug}
          />
        {/each}
      </ol>
    </div>
  {/if}

  <CommentComposerFields
    {draft}
    projectId={issue.project_id}
    projectSlug={issue.project_slug}
    attachments={issue.attachments}
    label="Comment on review {reviewNumber}"
    placeholder="What did you notice? What should change?"
    onSubmit={post}
  />

  {#if over}
    <!-- Sticky, so that it is seen at once from anywhere in a long checklist. -->
    <div class="review-bar sticky bottom-2 z-10 rounded-md border border-status-review bg-status-review-soft px-3 py-2">
      <p role="alert"><strong class="font-semibold">Not posted.</strong> {reason}</p>
      {#if !draft.empty}
        <p class="text-xs">
          Your answer is still here.
          {#if hasChoices}Marks and verdicts belong to one review. In a comment they become text, and in another review they are left out.{/if}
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
      <div class="grid gap-3 @xl:grid-cols-3">
        {#each VERDICTS as { verdict, effect, idle, pressed, border } (verdict)}
          {const chosen = $derived(draft.verdict === verdict)}
          <div>
            <button
              type="button"
              class={["w-full rounded-md border px-3 py-1.5 font-medium", border, chosen ? pressed : idle]}
              data-verdict={verdict}
              aria-pressed={chosen}
              aria-describedby="{uid}-{verdict}"
              onclick={(event) => choose(event, verdict)}
            >
              {#if chosen}<ChecklistMark mark="pass" />{/if}
              {CHOICES[verdict]}
            </button>
            <p class="mt-1 text-xs text-muted" id="{uid}-{verdict}">{effect}</p>
          </div>
        {/each}
      </div>
    </div>

    <!-- Sticky, so that the progress and the button stay in view in a long review. -->
    <div class="review-bar sticky bottom-0 z-10 -mx-3 -mb-2 flex items-center gap-3 rounded-b-md border-t border-line bg-canvas px-3 py-2">
      <button
        type="button"
        class={[primaryClass, "shrink-0", (missing || draft.busy) && "opacity-50"]}
        aria-disabled={missing !== "" || draft.busy}
        aria-describedby="{uid}-state"
        onclick={onPostClick}>{draft.busy ? "Posting…" : "Post review"}</button
      >
      <div class="min-w-0 text-xs" id="{uid}-state">
        {#if answers.length}<p class="text-muted" role="status">{checked} of {answers.length} checked</p>{/if}
        {#if error}
          <p class="text-fail" role="alert">{error}</p>
        {:else if missing}
          <p class={tried ? "font-medium text-fail" : "text-muted"} role={tried ? "alert" : undefined}>{missing}</p>
        {:else if draft.verdict}
          <p>
            {CHOICES[draft.verdict]}.
            {#if draft.verdict === "green" && concerns}
              <span class="font-medium text-verdict-amber">Note: {concerns}.</span>
            {/if}
          </p>
        {/if}
      </div>
    </div>
  {/if}
</section>

<style>
  /* Keeps the focus and the text cursor out from under the bar. */
  :global(html:has(.review-bar)) {
    scroll-padding-bottom: 5rem;
  }

  /* On a very low screen the bar would take too much room. */
  @media (max-height: 25rem) {
    .review-bar {
      position: static;
    }
  }
</style>
