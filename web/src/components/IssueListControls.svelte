<script lang="ts">
  import { listLabels } from "../lib/api";
  import { ASSIGNEE_TEXT, labelStyle } from "../lib/labels";
  import { issuesHref } from "../lib/router.svelte";
  import type {
    AssigneeFilter,
    IssueLabel,
    IssueListQuery,
    IssueSort,
    IssueSummary,
    IssueTab,
    Project,
    Status,
  } from "../lib/types";
  import { STATUS_TEXT, STATUSES } from "./IssueListShared";

  interface Props {
    filter: IssueListQuery;
    /** The tab on screen, also if the address doesn't name one. */
    tab: IssueTab;
    /** The status that narrows the open tab. */
    status: Status | undefined;
    counts: Record<IssueTab, number>;
    /** Their labels are offered where no single project says which there are. */
    issues: IssueSummary[];
    /** Read again after each change on the board, and the labels with them. */
    projects: Project[];
  }
  let { filter, tab, status, counts, issues, projects }: Props = $props();

  interface Option {
    text: string;
    change: IssueListQuery;
    active: boolean;
    /** Of a label. */
    colour?: string;
  }

  const SORT_TEXT: Record<IssueSort, string> = {
    updated: "Recently updated",
    newest: "Newest",
    oldest: "Oldest",
    comments: "Most commented",
  };
  const ASSIGNEE_FILTER_TEXT: Record<AssigneeFilter, string> = {
    human: ASSIGNEE_TEXT.human,
    agent: ASSIGNEE_TEXT.agent,
    none: ASSIGNEE_TEXT[""],
  };
  const keysOf = <K extends string>(record: Record<K, string>) => Object.keys(record) as K[];

  const uid = $props.id();
  let openMenu = $state<string | null>(null);
  let menus: HTMLElement;
  let projectLabels = $state.raw<{ projectId: number; labels: IssueLabel[] } | null>(null);

  $effect(() => {
    void projects;
    const projectId = filter.project_id;
    if (!projectId) return;
    const abort = new AbortController();
    listLabels(projectId, abort.signal).then(
      (labels) => {
        if (!abort.signal.aborted) projectLabels = { projectId, labels };
      },
      () => {}, // The labels of the issues do instead.
    );
    return () => abort.abort();
  });

  const labels = $derived.by<IssueLabel[]>(() => {
    if (projectLabels && projectLabels.projectId === filter.project_id) return projectLabels.labels;
    const byName = new Map(issues.flatMap((i) => i.labels).map((l) => [l.name, l]));
    return [...byName.values()].sort((a, b) => a.name.localeCompare(b.name));
  });

  const statusOptions = $derived<Option[]>([
    { text: "Any open", change: { status: undefined }, active: !status },
    ...STATUSES.filter((s) => s !== "closed").map((s) => ({ text: STATUS_TEXT[s], change: { status: s }, active: s === status })),
  ]);
  const assigneeOptions = $derived<Option[]>([
    { text: "Any", change: { assignee: undefined }, active: !filter.assignee },
    ...keysOf(ASSIGNEE_FILTER_TEXT).map((a) => ({
      text: ASSIGNEE_FILTER_TEXT[a],
      change: { assignee: a },
      active: a === filter.assignee,
    })),
  ]);
  const labelOptions = $derived<Option[]>([
    { text: "Any", change: { label: undefined }, active: !filter.label },
    ...labels.map((l) => ({ text: l.name, change: { label: l.name }, active: l.name === filter.label, colour: l.colour })),
  ]);
  const sortOptions = $derived<Option[]>(
    keysOf(SORT_TEXT).map((s) => ({
      text: SORT_TEXT[s],
      change: { sort: s === "updated" ? undefined : s },
      active: s === (filter.sort ?? "updated"),
    })),
  );

  function onkeydown(event: KeyboardEvent) {
    if (event.key !== "Escape" || !openMenu) return;
    event.preventDefault();
    document.getElementById(`${uid}-${openMenu}`)?.focus();
    openMenu = null;
  }
</script>

<!-- Closes the menu after a click on one of its links, or anywhere outside. -->
<svelte:window
  onclick={({ target }) => {
    if (!(target instanceof Element && menus.contains(target)) || target.closest("a")) openMenu = null;
  }}
/>

{#snippet tabLink(name: IssueTab, text: string)}
  <a
    class={["rounded-md px-2 py-1", tab === name ? "bg-hover font-semibold" : "text-muted hover:bg-hover hover:text-ink"]}
    href={issuesHref({ ...filter, tab: name === "open" ? undefined : name, status: undefined })}
    aria-current={tab === name ? "true" : undefined}>{text} ({counts[name]})</a
  >
{/snippet}

{#snippet menu(name: string, options: Option[])}
  {const open = $derived(openMenu === name)}
  <div class="sm:relative">
    <button
      id="{uid}-{name}"
      class="rounded-md px-2 py-1 text-muted hover:bg-hover hover:text-ink"
      aria-expanded={open}
      aria-controls={open ? `${uid}-${name}-options` : undefined}
      onclick={() => (openMenu = open ? null : name)}>{name} <span aria-hidden="true">▾</span></button
    >
    {#if open}
      <ul
        id="{uid}-{name}-options"
        class="absolute inset-x-0 top-full z-20 mt-1 max-h-80 overflow-y-auto rounded-md border border-line bg-canvas py-1 shadow-lg sm:left-auto sm:w-56"
        aria-label={name}
      >
        {#each options as { text, change, active, colour } (text + (colour ?? ""))}
          <li>
            <a
              class={["flex items-center gap-2 px-3 py-1.5 hover:bg-hover", active && "font-semibold"]}
              href={issuesHref({ ...filter, ...change })}
              aria-current={active ? "true" : undefined}
            >
              <span class="w-3 shrink-0" aria-hidden="true">{active ? "✓" : ""}</span>
              {#if colour}
                <span
                  class="size-3 shrink-0 rounded-full border border-(--label-border) bg-(--label-colour)"
                  style={labelStyle(colour)}
                  aria-hidden="true"
                ></span>
              {/if}
              <span class="min-w-0 break-words">{text}</span>
            </a>
          </li>
        {/each}
      </ul>
    {/if}
  </div>
{/snippet}

{#snippet removable(text: string, change: IssueListQuery)}
  <a
    class="rounded-full border border-line bg-surface px-2 py-0.5 text-xs hover:border-accent"
    href={issuesHref({ ...filter, ...change })}
  >
    <span class="sr-only">Remove filter:</span>
    {text} <span aria-hidden="true">×</span>
  </a>
{/snippet}

<div class="mb-2 flex flex-wrap items-center justify-between gap-x-4 gap-y-1">
  <nav class="flex gap-1" aria-label="Open or closed">
    {@render tabLink("open", "Open")}
    {@render tabLink("closed", "Closed")}
  </nav>
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="relative flex flex-wrap" bind:this={menus} {onkeydown}>
    {#if tab === "open"}{@render menu("Status", statusOptions)}{/if}
    {@render menu("Assignee", assigneeOptions)}
    {@render menu("Label", labelOptions)}
    {@render menu("Sort", sortOptions)}
  </div>
</div>

{#if status || filter.assignee || filter.label}
  <div class="mb-2 flex flex-wrap gap-2">
    {#if status}{@render removable(STATUS_TEXT[status], { status: undefined })}{/if}
    {#if filter.assignee}
      {@render removable(`Assignee: ${ASSIGNEE_FILTER_TEXT[filter.assignee]}`, { assignee: undefined })}
    {/if}
    {#if filter.label}{@render removable(`Label: ${filter.label}`, { label: undefined })}{/if}
  </div>
{/if}
