<script lang="ts">
  import IssueDetail from "./components/IssueDetail.svelte";
  import { reuse } from "./components/IssueDetailReuse";
  import IssueList from "./components/IssueList.svelte";
  import IssueListNew from "./components/IssueListNew.svelte";
  import Sidebar from "./components/Sidebar.svelte";
  import Toasts from "./components/Toasts.svelte";
  import { ApiError, getIssue, listIssues, listProjects, subscribeEvents, type Connection } from "./lib/api";
  import { issueHref, issuesHref, router, type Route } from "./lib/router.svelte";
  import { showToast } from "./lib/toast.svelte";
  import type { BoardEvent, IssueDetail as Issue, IssueFilter, IssueListQuery, IssueSummary, Project } from "./lib/types";

  let projects = $state.raw<Project[]>([]);
  let projectsLoaded = $state(false);
  // Each result remembers its route, so an old page never shows under a new address.
  let list = $state.raw<{ route: Route; issues: IssueSummary[] } | null>(null);
  let issue = $state.raw<Issue | null>(null);
  let failure = $state.raw<{ route: Route; message: string; missing: boolean } | null>(null);

  // A restart takes under 3 seconds, and the browser tries again about 3 seconds after the stream
  // drops. Waiting a little longer than that keeps a restart from flashing the message.
  const STOPPED_AFTER_MS = 5000;
  // The stream closes while the tab is hidden, but the number in the title has to stay right there.
  const HIDDEN_CHECK_MS = 30_000;
  let stopped = $state(false);

  let projectsVersion = $state(0);
  let viewVersion = $state(0);
  const route = $derived(router.route);

  $effect(() => {
    void projectsVersion;
    const abort = new AbortController();
    listProjects(abort.signal).then(
      (result) => {
        projects = result;
        projectsLoaded = true;
      },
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

  $effect(() => {
    let timer: ReturnType<typeof setTimeout> | undefined;
    function onConnection(connection: Connection) {
      // Each failed try reports "lost" again, so the wait counts from the first one.
      if (connection === "lost") {
        timer ??= setTimeout(() => (stopped = true), STOPPED_AFTER_MS);
        return;
      }
      clearTimeout(timer);
      timer = undefined;
      if (connection === "open") stopped = false;
    }
    const unsubscribe = subscribeEvents({ onEvent, onReconnect: refreshAll, onConnection });
    return () => {
      clearTimeout(timer);
      unsubscribe();
    };
  });

  $effect(() => {
    const timer = setInterval(() => {
      // Says nothing if it fails: nobody is looking, and the next try may work.
      if (document.hidden) listProjects().then((result) => (projects = result), () => {});
    }, HIDDEN_CHECK_MS);
    return () => clearInterval(timer);
  });

  async function loadView(target: Route, signal: AbortSignal) {
    try {
      if (target.name === "issue") {
        const result = await getIssue(target.id, signal);
        if (!signal.aborted) issue = reuse(issue, result);
      } else if (target.name === "queue" || target.name === "issues") {
        const issues = await listIssues(filterOf(queryOf(target)), signal);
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
    if (event.type === "project.changed" || event.type === "issue.changed" || event.type === "issue.deleted") projectsVersion++;
    // If this is the issue that was deleted, the answer is a 404, which the page explains.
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

  const queryOf = (target: Route): IssueListQuery =>
    target.name === "issues" ? target.filter : target.name === "queue" ? { status: "review" } : {};
  /** The part of an address that the board can filter by. It doesn't know tabs, sorting or "none". */
  const filterOf = ({ tab: _tab, sort: _sort, assignee, ...rest }: IssueListQuery): IssueFilter =>
    assignee === "human" || assignee === "agent" ? { ...rest, assignee } : rest;
  const messageOf = (err: unknown) => (err instanceof ApiError ? err.message : "Something went wrong.");
  const projectId = $derived(
    route.name === "issues" ? route.filter.project_id : route.name === "project_settings" ? route.projectId : undefined,
  );
  const project = $derived(projects.find((p) => p.id === projectId));
  const listHeading = $derived.by(() => {
    if (route.name === "queue") return "To review";
    return project?.name ?? (projectId ? "Project" : "All issues");
  });

  const title = $derived.by(() => {
    let page = "";
    if (route.name === "issue") page = issue?.id === route.id ? `#${route.id} ${issue.title}` : `#${route.id}`;
    else if (route.name === "new_issue") page = "New issue";
    else if (route.name === "project_settings") page = project ? `Settings of ${project.name}` : "Project settings";
    else if (route.name !== "not_found") page = listHeading;
    const waiting = projects.reduce((sum, p) => sum + p.counts.review, 0);
    return `${waiting ? `(${waiting}) ` : ""}${page ? `${page} · ` : ""}Review board`;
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
    const q = shownList && queryOf(shownList.route).q;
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

<svelte:head><title>{title}</title></svelte:head>

<div class="flex min-h-screen flex-col md:flex-row">
  <aside class="shrink-0 border-b border-line bg-surface p-3 md:w-60 md:border-r md:border-b-0">
    <Sidebar {projects} {route} onChanged={() => projectsVersion++} />
  </aside>

  <!-- While the message shows, the issue's status bar, which also sticks to the top, sits below it. -->
  <main class={["min-w-0 flex-1 px-4 pb-4 md:px-6", stopped && "stopped [&_.status-bar]:top-7"]}>
    <!-- Always here, with room of its own: screen readers then announce the message, and nothing
         moves when it appears. -->
    <div class="pointer-events-none sticky top-0 z-30 -mx-4 h-7 md:-mx-6" role="status">
      {#if stopped}
        <p
          class="pointer-events-auto flex min-h-full items-center justify-center border-b border-fail bg-fail-soft px-4 text-center font-medium text-fail"
        >
          Can't reach the board. Unposted text is kept.
        </p>
      {/if}
    </div>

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
      {:else if route.name === "new_issue"}
        <h1 class="mb-3 text-lg font-semibold">New issue</h1>
        <!-- The form chooses the project when it opens, so it needs them all. -->
        {#if projectsLoaded}
          {#key route}
            <IssueListNew
              {projects}
              projectId={route.projectId}
              onCreated={(created) => (location.hash = issueHref(created.id))}
              onCancel={() => (location.hash = issuesHref({ project_id: route.name === "new_issue" ? route.projectId : undefined }))}
            />
          {/key}
        {:else}
          <p class="text-muted">Loading…</p>
        {/if}
      {:else if route.name === "project_settings"}
        {#if project}
          <h1 class="mb-3 text-lg font-semibold break-words">Settings of {project.name}</h1>
          <p>
            There is nothing to set here yet.
            <a class="text-accent hover:underline" href={issuesHref({ project_id: project.id })}>Show its issues</a>
          </p>
        {:else if projectsLoaded}
          <p>This project doesn't exist. <a class="text-accent hover:underline" href={issuesHref()}>Show all issues</a></p>
        {:else}
          <p class="text-muted">Loading…</p>
        {/if}
      {:else if shownList}
        <IssueList
          heading={listHeading}
          issues={shownList.issues}
          {emptyText}
          filter={queryOf(route)}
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

<style>
  /* Keeps the focus, and whatever is scrolled to, out from under both bars. */
  :global(html:has(.stopped .status-bar)) {
    scroll-padding-top: 6rem;
  }
</style>
