<script lang="ts">
  import { ApiError, openProjectRepo } from "../lib/api";
  import { ASSIGNEE_TEXT } from "../lib/labels";
  import { issueHref, newIssueHref, projectSettingsHref } from "../lib/router.svelte";
  import { showToast } from "../lib/toast.svelte";
  import type { IssueListQuery, IssueSort, IssueSummary, IssueTab, Project } from "../lib/types";
  import IssueListBadge from "./IssueListBadge.svelte";
  import IssueListControls from "./IssueListControls.svelte";
  import IssueListLabel from "./IssueListLabel.svelte";
  import { authorName, buttonClass, plural, primaryClass } from "./IssueListShared";
  import IssueListSearch from "./IssueListSearch.svelte";
  import IssueListTime from "./IssueListTime.svelte";

  interface Props {
    heading: string;
    /** All that the board found, latest change first. This page applies the tab, the status, "none" and the order. */
    issues: IssueSummary[];
    emptyText: string;
    /** What the list shows now. Clicking a label adds to it. */
    filter: IssueListQuery;
    /** Shows the search box, tabs and menus that change the filter. Without them, all of `issues` is shown. */
    showFilter: boolean;
    projects: Project[];
    focusSearch?: boolean;
    onSearchFocused?: () => void;
  }
  let { heading, issues, emptyText, filter, showFilter, projects, focusSearch = false, onSearchFocused }: Props = $props();

  const byUpdate = (a: IssueSummary, b: IssueSummary) => b.updated_at.localeCompare(a.updated_at) || b.id - a.id;
  const ORDER: Record<IssueSort, (a: IssueSummary, b: IssueSummary) => number> = {
    updated: byUpdate,
    // Ids are given in the order of creation.
    newest: (a, b) => b.id - a.id,
    oldest: (a, b) => a.id - b.id,
    comments: (a, b) => b.comment_count - a.comment_count || byUpdate(a, b),
  };

  const project = $derived(projects.find((p) => p.id === filter.project_id));
  const tab = $derived<IssueTab>(filter.tab ?? (filter.status === "closed" ? "closed" : "open"));
  /** Only narrows the open tab, as closed issues all have the same status. */
  const status = $derived(tab === "open" && filter.status !== "closed" ? filter.status : undefined);

  const matching = $derived.by(() => {
    if (!filter.assignee) return issues;
    const assignee = filter.assignee === "none" ? "" : filter.assignee;
    return issues.filter((i) => i.assignee === assignee);
  });
  const closed = $derived(matching.filter((i) => i.status === "closed"));
  const open = $derived(matching.filter((i) => i.status !== "closed"));
  const shown = $derived.by(() => {
    if (!showFilter) return issues;
    const inTab = tab === "closed" ? closed : open.filter((i) => !status || i.status === status);
    return inTab.toSorted(ORDER[filter.sort ?? "updated"]);
  });
  const isLocalFolder = (value: string) => /^(?:[a-zA-Z]:[\\/]|\\\\)/.test(value.trim());

  async function openRepoFolder(id: number) {
    try {
      await openProjectRepo(id);
    } catch (err) {
      showToast(err instanceof ApiError ? err.message : "Could not open folder in File Explorer.", { tone: "error" });
    }
  }
</script>

{#snippet count(value: number, word: string, path: string)}
  {#if value}
    <span class="inline-flex items-center gap-1 text-xs text-muted" title={plural(value, word)}>
      <svg class="size-3.5" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" aria-hidden="true">
        <path d={path} stroke-linecap="round" stroke-linejoin="round" />
      </svg>
      <span aria-hidden="true">{value}</span><span class="sr-only">{plural(value, word)}</span>
    </span>
  {/if}
{/snippet}

<div class="mb-3 flex flex-wrap items-center gap-2">
  <div class="min-w-0">
    <h1 class="text-lg font-semibold break-words">{heading}</h1>
    {#if project?.repo_tag}
      <!-- Web addresses open in the browser; local Windows paths open in File Explorer. -->
      {#if /^https?:\/\//i.test(project.repo_tag)}
        <a class="text-xs break-all text-accent hover:underline" href={project.repo_tag} target="_blank" rel="noopener noreferrer"
          >{project.repo_tag}</a
        >
      {:else if isLocalFolder(project.repo_tag)}
        <button
          type="button"
          class="text-left font-mono text-xs break-all text-accent hover:underline"
          title="Open folder in File Explorer"
          onclick={() => openRepoFolder(project.id)}>{project.repo_tag}</button
        >
      {:else}
        <span class="font-mono text-xs break-all text-muted">{project.repo_tag}</span>
      {/if}
    {/if}
  </div>
  <div class="ml-auto flex gap-2">
    {#if project}<a class={buttonClass} href={projectSettingsHref(project.id)}>Settings</a>{/if}
    <a class={primaryClass} href={newIssueHref(filter.project_id)}>New issue</a>
  </div>
</div>

{#if showFilter}
  <IssueListSearch {filter} autoFocus={focusSearch} onFocused={onSearchFocused} />
  <p class="sr-only" role="status">{filter.q ? `${plural(shown.length, `${tab} issue`)} found` : ""}</p>
  <IssueListControls {filter} {tab} {status} counts={{ open: open.length, closed: closed.length }} {issues} {projects} />
{/if}

{#if shown.length}
  <ul class="divide-y divide-line rounded-md border border-line">
    {#each shown as issue (issue.id)}
      <li class="grid grid-cols-[2.25rem_minmax(0,1fr)] gap-x-2 gap-y-1 px-3 py-2 hover:bg-surface sm:grid-cols-[2.25rem_minmax(0,1fr)_auto]">
        <span class="text-muted tabular-nums">#{issue.number}</span>
        <div class="min-w-0">
          <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
            <a class="max-w-full font-medium break-words hover:text-accent" href={issueHref(issue.project_slug, issue.number)}>{issue.title}</a>
            {#each issue.labels as label (label.name)}<IssueListLabel {label} {filter} />{/each}
          </div>
          <div class="mt-0.5 flex flex-wrap items-center gap-x-3 text-xs text-muted">
            <span>opened <IssueListTime iso={issue.created_at} /> by {authorName(issue)}</span>
            {#if !filter.project_id}<span>{issue.project_slug}</span>{/if}
            {#if issue.repo_ref}
              <span class="max-w-56 truncate font-mono" title={issue.repo_ref}>{issue.repo_ref}</span>
            {/if}
            {#if issue.assignee}<span>Assigned to {ASSIGNEE_TEXT[issue.assignee]}</span>{/if}
            <span>Updated <IssueListTime iso={issue.updated_at} /></span>
            {#if issue.waiting_on === "agent"}
              <span class="font-medium text-ink" title="No agent has answered your last message yet">
                <span aria-hidden="true">→</span> Waiting for an agent
              </span>
            {/if}
          </div>
        </div>
        <div class="col-start-2 flex flex-wrap items-center gap-2 sm:col-start-3 sm:justify-end sm:self-start">
          {@render count(issue.attachment_count, "file", "M13 7.5 8 12.5a3 3 0 0 1-4.3-4.2l5.5-5.5a2 2 0 0 1 2.9 2.8l-5.4 5.4a1 1 0 0 1-1.4-1.4L10 5")}
          {@render count(issue.comment_count, "comment", "M2.5 3h11v8H7l-3 2.5V11H2.5z")}
          <!-- During a review, the last verdict is about an older one. -->
          {#if issue.latest_verdict && issue.status !== "review"}<IssueListBadge verdict={issue.latest_verdict} />{/if}
          <IssueListBadge status={issue.status} />
        </div>
      </li>
    {/each}
  </ul>
{:else}
  <p class="rounded-md border border-line p-6 text-center break-words text-muted">
    <!-- The board found some, but they are on the other tab or have been filtered out here. -->
    {issues.length ? `No ${tab} issues found.` : emptyText}
  </p>
{/if}
