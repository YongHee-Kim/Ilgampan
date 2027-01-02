<script lang="ts">
  import { tick, type Snippet } from "svelte";
  import { ApiError, updateIssue } from "../lib/api";
  import { copyLink } from "../lib/copy-link";
  import { picturesIn } from "../lib/markdown";
  import { issueHref } from "../lib/router.svelte";
  import type { Attachment, Comment, IssueDetail, IssueEvent, IssuePatch } from "../lib/types";
  import Attachments from "./Attachments.svelte";
  import CommentComposer from "./CommentComposer.svelte";
  import IssueDetailComment from "./IssueDetailComment.svelte";
  import IssueDetailEvents from "./IssueDetailEvents.svelte";
  import IssueDetailField from "./IssueDetailField.svelte";
  import { reuse } from "./IssueDetailReuse";
  import IssueDetailSidebar from "./IssueDetailSidebar.svelte";
  import { toggleTask } from "./IssueDetailTasks";
  import IssueListBadge from "./IssueListBadge.svelte";
  import { authorName, buttonClass, linkButtonClass } from "./IssueListShared";
  import IssueListTime from "./IssueListTime.svelte";
  import MarkdownView from "./MarkdownView.svelte";

  interface Props {
    issue: IssueDetail;
    /** Call after a change. Pass the new issue if the server returned one; otherwise it is fetched again. */
    onChanged: (updated?: IssueDetail) => void;
    /** The comment that the address names. The page goes there once it has it. */
    focusCommentId?: number;
    onDeleted?: () => void;
    /** Shown in the side column, after the other details. */
    sidebarExtra?: Snippet;
  }
  let { issue, onChanged, focusCommentId, onDeleted, sidebarExtra }: Props = $props();

  const NONE: Attachment[] = [];
  let timeline: HTMLOListElement;
  let page = $state<HTMLElement>();
  let composer: CommentComposer;
  let description: IssueDetailField;
  let editingDescription = $state(false);

  const reviewIds = $derived(issue.comments.filter((c) => c.kind === "review_request").map((c) => c.id));
  const latestReviewId = $derived(reviewIds.at(-1));

  type Entry = { key: string; comment: Comment } | { key: string; events: IssueEvent[] };
  /** Comments and changes, oldest first. Both lists are in order, and times are whole seconds in UTC. */
  const entries = $derived.by(() => {
    const result: Entry[] = [];
    let next = 0;
    // In the same second, the comment comes first, because it is what caused the change.
    function addEvents(before?: string) {
      const from = next;
      while (next < issue.events.length && (before === undefined || issue.events[next].created_at < before)) next++;
      if (next > from) result.push({ key: `event-${issue.events[from].id}`, events: issue.events.slice(from, next) });
    }
    for (const comment of issue.comments) {
      addEvents(comment.created_at);
      result.push({ key: `comment-${comment.id}`, comment });
    }
    addEvents();
    return result;
  });

  /** The description after each edit, by event id. An event only has the text before, so the next one tells. */
  const edited = $derived.by(() => {
    const result = new Map<number, string>();
    let after = issue.body;
    for (const event of issue.events.toReversed()) {
      if (event.kind !== "body") continue;
      result.set(event.id, after);
      after = event.old;
    }
    return result;
  });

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

  // An older copy of the issue may be on the page first, without the comment.
  const linkedId = $derived(issue.comments.some((c) => c.id === focusCommentId) ? focusCommentId : undefined);
  $effect(() => {
    const id = linkedId;
    // Afterwards, because a new address also scrolls the page to its top.
    if (id !== undefined) void tick().then(() => id === linkedId && goTo(id));
  });

  function goTo(commentId: number | undefined) {
    const target = timeline?.querySelector<HTMLElement>(`[data-comment-id="${commentId}"]`);
    target?.scrollIntoView();
    target?.focus({ preventScroll: true });
  }

  async function change(patch: IssuePatch) {
    onChanged(await updateIssue(issue.id, patch));
  }

  let toggling = $state(false);
  let taskError = $state("");
  /** Counts boxes that weren't saved. The description is then shown afresh, or the box would keep its new look. */
  let refusedTasks = $state(0);

  /**
   * Ticks or clears a box of a task list in the description, counted from 0. If the description has changed on the
   * board, nothing is saved, and the new one is fetched. While one box is being saved, others are ignored.
   */
  export async function toggleDescriptionTask(index: number, checked: boolean): Promise<void> {
    if (toggling) return;
    const body = toggleTask(issue.body, index, checked);
    if (body === issue.body) return;
    toggling = true;
    taskError = "";
    try {
      if (body === null) throw new ApiError(409, "");
      await change({ body, expected_body: issue.body });
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        taskError = "The description has changed since this page showed it, so the box wasn't changed. Look at the new one and try again.";
        onChanged();
      } else {
        taskError = err instanceof ApiError ? err.message : "The box couldn't be changed.";
      }
      refusedTasks++;
    } finally {
      toggling = false;
    }
  }
</script>

<div bind:this={page}>
  <IssueDetailField name="title" value={issue.title} required save={(title) => change({ title: title.trim() })}>
    <h1 class="text-lg font-semibold break-words">
      {issue.title} <span class="font-normal text-muted">#{issue.number}</span>
    </h1>
  </IssueDetailField>

  <div class="status-bar sticky top-0 z-10 -mx-1 mt-1 mb-3 flex min-h-11 flex-wrap items-center gap-2 border-b border-line bg-canvas px-1 py-1.5">
    <IssueListBadge status={issue.status} />
    {#if issue.waiting_on === "agent"}
      <span class="text-xs font-medium"><span aria-hidden="true">→</span> Waiting for an agent</span>
    {/if}
    {#if latestReviewId !== undefined}
      <button type="button" class={[buttonClass, "ml-auto py-1"]} onclick={() => goTo(latestReviewId)}>Latest review</button>
    {/if}
  </div>

  <div class="grid grid-cols-1 gap-x-6 gap-y-4 lg:grid-cols-[minmax(0,1fr)_16rem]">
    <!-- First here, because on a narrow screen it comes right below the title. -->
    <div class="min-w-0 lg:col-start-2 lg:row-start-1">
      <IssueDetailSidebar {issue} {onChanged} {onDeleted} extra={sidebarExtra} />
    </div>

    <div class="min-w-0 lg:col-start-1 lg:row-start-1">
      <section class="mb-3 rounded-md border border-line" aria-label="Description">
        <header class="flex flex-wrap items-center gap-x-2 gap-y-1 rounded-t-md border-b border-line bg-surface px-3 py-1.5 text-xs">
          <span>
            <span class="font-medium">{authorName(issue)}</span>
            <span class="text-muted">opened this <IssueListTime iso={issue.created_at} /></span>
          </span>
          <span class="ml-auto flex flex-wrap gap-x-3">
            <button
              type="button"
              class={linkButtonClass}
              aria-label="Edit description"
              disabled={editingDescription}
              onclick={(event) => description.edit(event.currentTarget)}>Edit</button
            >
            <button
              type="button"
              class={linkButtonClass}
              aria-label="Copy link to issue"
              onclick={() => copyLink(issueHref(issue.project_slug, issue.number), "issue")}>Copy link</button
            >
          </span>
        </header>
        <div class="flex flex-col gap-3 px-3 py-2">
          <IssueDetailField
            bind:this={description}
            bind:editing={editingDescription}
            name="description"
            value={issue.body}
            multiline
            button={false}
            issueId={issue.id}
            projectId={issue.project_id}
            projectSlug={issue.project_slug}
            attachments={issue.attachments}
            save={(body, files) => change({ body, attachment_ids: files })}
          >
            {#if issue.body}
              {#key refusedTasks}
                <MarkdownView
                  text={issue.body}
                  attachments={issue.attachments}
                  projectId={issue.project_id}
                  projectSlug={issue.project_slug}
                  onToggleTask={toggleDescriptionTask}
                  taskDisabled={toggling}
                />
              {/key}
            {:else}<p class="text-muted">No description.</p>{/if}
          </IssueDetailField>
          {#if taskError}<p class="text-fail" role="alert">{taskError}</p>{/if}
          {#if bodyFiles.length}<Attachments attachments={bodyFiles} />{/if}
        </div>
      </section>

      <ol class="mb-4 flex flex-col gap-3" aria-label="Timeline" bind:this={timeline}>
        {#each entries as entry (entry.key)}
          {#if "events" in entry}
            <li><IssueDetailEvents events={entry.events} {edited} /></li>
          {:else}
            {const comment = $derived(entry.comment)}
            {const files = $derived(filesOf[comment.id] ?? NONE)}
            {const waiting = $derived(issue.status === "review" && comment.id === latestReviewId)}
            <li
              class={["rounded-md", comment.id === linkedId && "ring-2 ring-accent ring-offset-2 ring-offset-canvas"]}
              data-comment-id={comment.id}
              tabindex="-1"
              aria-current={comment.id === linkedId ? "location" : undefined}
            >
              <IssueDetailComment
                {issue}
                {comment}
                {waiting}
                latestReview={comment.id === latestReviewId}
                reviewNumber={reviewIds.indexOf(comment.review_id ?? comment.id) + 1}
                attachments={files}
                {onChanged}
                onQuote={(text) => composer.quote(text)}
              />
            </li>
          {/if}
        {/each}
      </ol>

      <CommentComposer
        bind:this={composer}
        issueId={issue.id}
        projectId={issue.project_id}
        projectSlug={issue.project_slug}
        inReview={issue.status === "review"}
        attachments={issue.attachments}
        onPosted={() => onChanged()}
        status={issue.status}
        onStatusChange={(status) => change({ status })}
      />
    </div>
  </div>
</div>

<style>
  /* Keeps the focus, and whatever is scrolled to, out from under the bar. */
  :global(html:has(.status-bar)) {
    scroll-padding-top: 4rem;
  }
</style>
