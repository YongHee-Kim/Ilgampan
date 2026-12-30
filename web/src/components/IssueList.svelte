<script lang="ts">
  import { issueHref, issuesHref } from "../lib/router.svelte";
  import type { IssueListQuery, IssueSummary, Project } from "../lib/types";
  import IssueListBadge from "./IssueListBadge.svelte";
  import IssueListLabel from "./IssueListLabel.svelte";
  import IssueListNew from "./IssueListNew.svelte";
  import { primaryClass, STATUS_TEXT } from "./IssueListShared";
  import IssueListSearch from "./IssueListSearch.svelte";
  import IssueListTime from "./IssueListTime.svelte";

  interface Props {
    heading: string;
    issues: IssueSummary[];
    emptyText: string;
    /** What the list shows now. Clicking a label adds to it. */
    filter: IssueListQuery;
    /** Shows the search box, and the filter with links that remove its parts. */
    showFilter: boolean;
    projects: Project[];
  }
  let { heading, issues, emptyText, filter, showFilter, projects }: Props = $props();

  let creating = $state(false);
  const plural = (count: number, word: string) => `${count} ${word}${count === 1 ? "" : "s"}`;
</script>

{#snippet removable(text: string, rest: IssueListQuery)}
  <a class="rounded-full border border-line bg-surface px-2 py-0.5 text-xs hover:border-accent" href={issuesHref(rest)}>
    <span class="sr-only">Remove filter:</span>
    {text} <span aria-hidden="true">×</span>
  </a>
{/snippet}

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
  <h1 class="min-w-0 text-lg font-semibold break-words">{heading}</h1>
  {#if showFilter && filter.status}
    {@render removable(STATUS_TEXT[filter.status], { ...filter, status: undefined })}
  {/if}
  {#if showFilter && filter.label}
    {@render removable(`Label: ${filter.label}`, { ...filter, label: undefined })}
  {/if}
  {#if !creating}
    <button class={[primaryClass, "ml-auto"]} onclick={() => (creating = true)}>New issue</button>
  {/if}
</div>

{#if showFilter}
  <IssueListSearch {filter} />
  <p class="sr-only" role="status">{filter.q ? `${plural(issues.length, "issue")} found` : ""}</p>
{/if}

{#if creating}
  <IssueListNew
    {projects}
    projectId={filter.project_id}
    onCreated={(issue) => (location.hash = issueHref(issue.id))}
    onCancel={() => (creating = false)}
  />
{/if}

{#if issues.length}
  <ul class="divide-y divide-line rounded-md border border-line">
    {#each issues as issue (issue.id)}
      <li class="grid grid-cols-[2.25rem_minmax(0,1fr)] gap-x-2 gap-y-1 px-3 py-2 hover:bg-surface sm:grid-cols-[2.25rem_minmax(0,1fr)_auto]">
        <span class="text-muted tabular-nums">#{issue.id}</span>
        <div class="min-w-0">
          <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
            <a class="max-w-full font-medium break-words hover:text-accent" href={issueHref(issue.id)}>{issue.title}</a>
            {#each issue.labels as label (label.name)}<IssueListLabel {label} {filter} />{/each}
          </div>
          <div class="mt-0.5 flex flex-wrap items-center gap-x-3 text-xs text-muted">
            <span>{issue.project_slug}</span>
            {#if issue.repo_ref}
              <span class="max-w-56 truncate font-mono" title={issue.repo_ref}>{issue.repo_ref}</span>
            {/if}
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
  <p class="rounded-md border border-line p-6 text-center break-words text-muted">{emptyText}</p>
{/if}
