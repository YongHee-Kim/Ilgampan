<script lang="ts">
  import { tick } from "svelte";
  import { ApiError, updateIssue } from "../lib/api";
  import { picturesIn } from "../lib/markdown";
  import { issuesHref } from "../lib/router.svelte";
  import type { Attachment, IssueDetail, IssuePatch, Status } from "../lib/types";
  import Attachments from "./Attachments.svelte";
  import CommentComposer from "./CommentComposer.svelte";
  import IssueDetailComment from "./IssueDetailComment.svelte";
  import IssueDetailField from "./IssueDetailField.svelte";
  import { reuse } from "./IssueDetailReuse";
  import IssueListLabel from "./IssueListLabel.svelte";
  import { authorName, buttonClass, splitLabels, STATUS_TEXT, STATUSES } from "./IssueListShared";
  import IssueListTime from "./IssueListTime.svelte";
  import MarkdownView from "./MarkdownView.svelte";

  interface Props {
    issue: IssueDetail;
    /** Call after a change. Pass the new issue if the server returned one; otherwise it is fetched again. */
    onChanged: (updated?: IssueDetail) => void;
  }
  let { issue, onChanged }: Props = $props();

  const NONE: Attachment[] = [];
  let statusError = $state("");
  let savingStatus = $state(false);
  let timeline: HTMLOListElement;
  let page = $state<HTMLElement>();

  const reviewIds = $derived(issue.comments.filter((c) => c.kind === "review_request").map((c) => c.id));
  const latestReviewId = $derived(reviewIds.at(-1));

  // Key 0 is the issue body. A list keeps its identity while its files stay the same, so players keep playing.
  let previous: Record<number, Attachment[]> = {};
  const filesOf = $derived.by(() => {
    const groups: Record<number, Attachment[]> = {};
    // A picture that the text shows isn't listed again. In a set, it is still needed for comparing.
    const shown = new Map([[0, picturesIn(issue.body)], ...issue.comments.map((c) => [c.id, picturesIn(c.body)] as const)]);
    for (const a of issue.attachments) {
      const owner = a.comment_id ?? 0;
      if (a.media_type === "image" && !a.set && shown.get(owner)?.has(a.url)) continue;
      (groups[owner] ??= []).push(a);
    }
    return (previous = reuse(previous, groups));
  });
  const bodyFiles = $derived(filesOf[0] ?? NONE);

  // A new comment appears above the comment box. Scroll with it, so that the box stays where the user is typing.
  $effect.pre(() => {
    void issue;
    const field = document.activeElement;
    if (!field || !page?.contains(field)) return;
    const { top, bottom } = field.getBoundingClientRect();
    if (bottom < 0 || top > window.innerHeight) return;
    void tick().then(() => {
      if (document.activeElement !== field) return;
      const moved = field.getBoundingClientRect().top - top;
      if (moved) window.scrollBy(0, moved);
    });
  });

  async function change(patch: IssuePatch) {
    onChanged(await updateIssue(issue.id, patch));
  }

  async function changeStatus(event: Event & { currentTarget: HTMLSelectElement }) {
    const select = event.currentTarget;
    savingStatus = true;
    statusError = "";
    try {
      await change({ status: select.value as Status });
    } catch (err) {
      statusError = err instanceof ApiError ? err.message : "The status couldn't be changed.";
      select.value = issue.status;
    } finally {
      savingStatus = false;
    }
  }

  function goToLatestReview() {
    const target = timeline.querySelector<HTMLElement>(`[data-comment-id="${latestReviewId}"]`);
    target?.scrollIntoView();
    target?.focus({ preventScroll: true });
  }
</script>

<div bind:this={page}>
  <IssueDetailField name="title" value={issue.title} required save={(title) => change({ title: title.trim() })}>
    <h1 class="text-lg font-semibold break-words">
      {issue.title} <span class="font-normal text-muted">#{issue.id}</span>
    </h1>
  </IssueDetailField>
  <p class="mt-0.5 text-xs text-muted">
    <a class="text-accent hover:underline" href={issuesHref({ project_id: issue.project_id })}>{issue.project_slug}</a>,
    opened by {issue.author === "human" ? "you" : authorName(issue)} <IssueListTime iso={issue.created_at} />
    {#if issue.waiting_on === "agent"}
      <span class="ml-2 font-medium text-ink"><span aria-hidden="true">→</span> Waiting for an agent</span>
    {/if}
  </p>

  <div class="status-bar sticky top-0 z-10 -mx-1 my-2 flex flex-wrap items-center gap-2 border-b border-line bg-canvas px-1 py-2">
    <label class="flex items-center gap-2">
      <span class="font-medium">Status</span>
      <select
        class="rounded-md border border-control bg-canvas px-2 py-1"
        value={issue.status}
        disabled={savingStatus}
        onchange={changeStatus}
      >
        {#each STATUSES as status (status)}
          <!-- Only an agent can start a review. -->
          {#if status !== "review" || issue.status === "review"}
            <option value={status}>{STATUS_TEXT[status]}</option>
          {/if}
        {/each}
      </select>
    </label>
    {#if latestReviewId !== undefined}
      <button class={[buttonClass, "ml-auto py-1"]} onclick={goToLatestReview}>Latest review</button>
    {/if}
    {#if statusError}<p class="w-full text-fail" role="alert">{statusError}</p>{/if}
  </div>

  <dl class="mb-3 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1">
    <dt class="text-muted">Labels</dt>
    <dd>
      <IssueDetailField
        name="labels"
        value={issue.labels.map((label) => label.name).join(", ")}
        hint="Separate labels with commas."
        save={(text) => change({ labels: splitLabels(text) })}
      >
        <span class="flex flex-wrap items-center gap-1">
          {#each issue.labels as label (label.name)}<IssueListLabel {label} />{:else}<span class="text-muted">None</span>{/each}
        </span>
      </IssueDetailField>
    </dd>
    <dt class="text-muted">Branch or commit</dt>
    <dd>
      <IssueDetailField name="branch or commit" value={issue.repo_ref} save={(text) => change({ repo_ref: text.trim() })}>
        {#if issue.repo_ref}<span class="font-mono text-xs break-all">{issue.repo_ref}</span>
        {:else}<span class="text-muted">None</span>{/if}
      </IssueDetailField>
    </dd>
  </dl>

  <section class="mb-4 flex flex-col gap-3" aria-label="Description">
    <IssueDetailField name="description" value={issue.body} multiline attachments={issue.attachments} save={(body) => change({ body })}>
      {#if issue.body}<MarkdownView text={issue.body} attachments={issue.attachments} />
      {:else}<p class="text-muted">No description.</p>{/if}
    </IssueDetailField>
    {#if bodyFiles.length}<Attachments attachments={bodyFiles} />{/if}
  </section>

  <ol class="mb-4 flex flex-col gap-3" aria-label="Timeline" bind:this={timeline}>
    {#each issue.comments as comment (comment.id)}
      {const files = $derived(filesOf[comment.id] ?? NONE)}
      {const waiting = $derived(issue.status === "review" && comment.id === latestReviewId)}
      <li class="rounded-md" data-comment-id={comment.id} tabindex="-1">
        <IssueDetailComment
          {issue}
          {comment}
          {waiting}
          reviewNumber={reviewIds.indexOf(comment.review_id ?? comment.id) + 1}
          attachments={files}
          {onChanged}
        />
      </li>
    {/each}
  </ol>

  <CommentComposer
    issueId={issue.id}
    inReview={issue.status === "review"}
    attachments={issue.attachments}
    onPosted={() => onChanged()}
  />
</div>

<style>
  /* Keeps the focus, and whatever is scrolled to, out from under the bar. */
  :global(html:has(.status-bar)) {
    scroll-padding-top: 4rem;
  }
</style>
