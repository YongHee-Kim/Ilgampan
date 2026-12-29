<script lang="ts">
  import IssueDetail from "./components/IssueDetail.svelte";
  import { reuse } from "./components/IssueDetailReuse";
  import IssueList from "./components/IssueList.svelte";
  import Sidebar from "./components/Sidebar.svelte";
  import Toasts from "./components/Toasts.svelte";
  import { ApiError, getIssue, listIssues, listProjects, subscribeEvents } from "./lib/api";
  import { issueHref, issuesHref, router, type Route } from "./lib/router.svelte";
  import { showToast } from "./lib/toast.svelte";
  import type { BoardEvent, IssueDetail as Issue, IssueFilter, IssueSummary, Project } from "./lib/types";

  let projects = $state.raw<Project[]>([]);
  // Each result remembers its route, so an old page never shows under a new address.
  let list = $state.raw<{ route: Route; issues: IssueSummary[] } | null>(null);
  let issue = $state.raw<Issue | null>(null);
  let failure = $state.raw<{ route: Route; message: string; missing: boolean } | null>(null);

  let projectsVersion = $state(0);
  let viewVersion = $state(0);
  const route = $derived(router.route);

  $effect(() => {
    void projectsVersion;
    const abort = new AbortController();
    listProjects(abort.signal).then(
      (result) => (projects = result),
      (err) => {
        if (!abort.signal.aborted) showToast(messageOf(err), { tone: "error" });
      },
    );
    return () => abort.abort();
  });

  $effect(() => {
    void viewVersion;
    const abort = new AbortController();
    void loadView(route, abort.signal);
    return () => abort.abort();
  });

  // A new page starts at the top. A live update keeps its place.
  $effect(() => {
    void route;
    document.documentElement.scrollTop = 0;
  });

  $effect(() => subscribeEvents({ onEvent, onReconnect: refreshAll }));

  async function loadView(target: Route, signal: AbortSignal) {
    try {
      if (target.name === "issue") {
        const result = await getIssue(target.id, signal);
        if (!signal.aborted) issue = reuse(issue, result);
      } else if (target.name !== "not_found") {
        const issues = await listIssues(filterOf(target), signal);
        if (!signal.aborted) list = { route: target, issues: reuse(list?.issues, issues) };
      }
      if (!signal.aborted) failure = null;
    } catch (err) {
      if (!signal.aborted) {
        const missing = target.name === "issue" && err instanceof ApiError && err.status === 404;
        failure = { route: target, message: messageOf(err), missing };
      }
    }
  }

  function onEvent(event: BoardEvent) {
    // Status changes alter the counts beside each project.
    if (event.type === "project.changed" || event.type === "issue.changed") projectsVersion++;
    if (route.name !== "issue" || event.type === "project.changed" || event.issue_id === route.id) viewVersion++;
    if (event.type === "comment.created" && event.kind === "review_request") {
      showToast(`New review on #${event.issue_id}`, { href: issueHref(event.issue_id) });
    }
  }

  function refreshAll() {
    projectsVersion++;
    viewVersion++;
  }

  function onChanged(updated?: Issue) {
    if (!updated) viewVersion++;
    // The user may have moved on while it was being saved.
    else if (route.name === "issue" && route.id === updated.id) issue = reuse(issue, updated);
  }

  const filterOf = (target: Route): IssueFilter =>
    target.name === "issues" ? target.filter : target.name === "queue" ? { status: "review" } : {};
  const messageOf = (err: unknown) => (err instanceof ApiError ? err.message : "Something went wrong.");
  const project = $derived(
    route.name === "issues" ? projects.find((p) => p.id === route.filter.project_id) : undefined,
  );
  const listHeading = $derived.by(() => {
    if (route.name === "queue") return "To review";
    return project?.name ?? (filterOf(route).project_id ? "Project" : "All issues");
  });

  // While a search loads, the old results stay, so the search box keeps the focus.
  const shownList = $derived(list && (list.route === route || sameButSearch(list.route, route)) ? list : null);
  function sameButSearch(a: Route, b: Route): boolean {
    if (a.name !== "issues" || b.name !== "issues") return false;
    return issuesHref({ ...a.filter, q: "" }) === issuesHref({ ...b.filter, q: "" });
  }
  // Names the search that these results are for, not the one still loading.
  const emptyText = $derived.by(() => {
    if (route.name === "queue") return "Nothing to review.";
    const q = shownList && filterOf(shownList.route).q;
    return q ? `No issues match “${q}”.` : "No issues found.";
  });

  // A file dropped beside the comment box would replace the page, and lose the text on it.
  function onStrayDrag(event: DragEvent) {
    if (event.defaultPrevented || !event.dataTransfer?.types.includes("Files")) return;
    event.preventDefault();
    event.dataTransfer.dropEffect = "none";
  }
</script>

<svelte:window ondragover={onStrayDrag} ondrop={onStrayDrag} />

<div class="flex min-h-screen flex-col md:flex-row">
  <aside class="shrink-0 border-b border-line bg-surface p-3 md:w-60 md:border-r md:border-b-0">
    <Sidebar {projects} {route} onChanged={() => projectsVersion++} />
  </aside>

  <main class="min-w-0 flex-1 px-4 py-4 md:px-6">
    <div class="mx-auto max-w-5xl">
      {#if failure?.route === route}
        <p class="mb-4 rounded-md border border-fail bg-fail-soft px-3 py-2 text-fail" role="alert">
          {#if failure.missing && route.name === "issue"}
            Issue #{route.id} doesn't exist. It may have been deleted.
            <a class="underline" href="#/issues">Show all issues</a>
          {:else}
            {failure.message}
          {/if}
        </p>
      {/if}

      {#if route.name === "not_found"}
        <p>This page doesn't exist. <a class="text-accent hover:underline" href="#/">Go to your reviews</a></p>
      {:else if route.name === "issue"}
        {#if issue?.id === route.id}
          <!-- Keyed by id, so a live update keeps a half-written comment. -->
          {#key issue.id}
            <IssueDetail {issue} {onChanged} />
          {/key}
        {:else if failure?.route !== route}
          <p class="text-muted">Loading…</p>
        {/if}
      {:else if shownList}
        <IssueList
          heading={listHeading}
          issues={shownList.issues}
          {emptyText}
          filter={filterOf(route)}
          showFilter={route.name === "issues"}
          {projects}
        />
      {:else if failure?.route !== route}
        <p class="text-muted">Loading…</p>
      {/if}
    </div>
  </main>
</div>

<Toasts />
