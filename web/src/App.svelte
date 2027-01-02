<script lang="ts">
  import { untrack } from "svelte";
  import Footer from "./components/Footer.svelte";
  import GlobalSettings from "./components/GlobalSettings.svelte";
  import IssueDetail from "./components/IssueDetail.svelte";
  import { reuse } from "./components/IssueDetailReuse";
  import IssueList from "./components/IssueList.svelte";
  import IssueMentionedIn from "./components/IssueMentionedIn.svelte";
  import { isPageKey } from "./components/KeyboardHelpKeys";
  import NewIssuePage from "./components/NewIssuePage.svelte";
  import ProjectSettings from "./components/ProjectSettings.svelte";
  import Sidebar from "./components/Sidebar.svelte";
  import StandaloneNav from "./components/StandaloneNav.svelte";
  import Toasts from "./components/Toasts.svelte";
  import UserGuide from "./components/UserGuide.svelte";
  import { ApiError, getIssue, listIssues, listProjects, subscribeEvents, type Connection } from "./lib/api";
  import { invalidateRefs } from "./lib/refs.svelte";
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
  let focusSearch = $state(false);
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

  // Key the view fetch on what actually changes the server request, so switching tab/status/sort/assignee=none
  // or jumping to ?comment=N does not refetch or flash "Loading…".
  const filterKey = (filter: IssueListQuery, withSearch = true) => {
    const server = filterOf(filter);
    return JSON.stringify([server.project_id ?? 0, server.assignee ?? "", server.label ?? "", withSearch ? (server.q ?? "") : ""]);
  };

  const viewKey = $derived.by(() => {
    if (route.name === "issue") return `issue:${route.projectSlug}/${route.number}`;
    if (route.name === "queue") return "queue";
    if (route.name === "issues") return `issues:${filterKey(route.filter)}`;
    return "";
  });

  $effect(() => {
    void viewVersion;
    const key = viewKey;
    const target = untrack(() => route);
    if (!key) return;
    const abort = new AbortController();
    void loadView(target, abort.signal);
    return () => abort.abort();
  });

  // A new page starts at the top. A live update, comment jump, or client-side list change keeps its place.
  let previousPageKey = "";
  $effect(() => {
    const pageKey =
      route.name === "issue"
        ? `issue:${route.projectSlug}/${route.number}`
        : route.name === "issues"
          ? `issues:${filterKey(route.filter)}`
          : route.name === "new_issue"
            ? `new_issue:${route.projectId ?? ""}`
            : route.name === "project_settings"
              ? `project_settings:${route.projectId}`
              : route.name;
    if (pageKey !== previousPageKey) {
      previousPageKey = pageKey;
      document.documentElement.scrollTop = 0;
    }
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
        const result = await getIssue(target.projectSlug, target.number, signal);
        if (!signal.aborted) issue = reuse(issue, result);
      } else if (target.name === "queue" || target.name === "issues") {
        const issues = await listIssues(serverFilterOf(target), signal);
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

  /** Whether the address names this issue. */
  const isShown = (projectSlug: string, number: number) =>
    route.name === "issue" && route.projectSlug === projectSlug && route.number === number;

  function onEvent(event: BoardEvent) {
    // Status changes alter the counts beside each project.
    if (event.type === "project.changed" || event.type === "issue.changed" || event.type === "issue.deleted") projectsVersion++;
    if (event.type === "issue.changed" || event.type === "issue.deleted") invalidateRefs(event.project_id, [event.issue_number]);
    // If this is the issue that was deleted, the answer is a 404, which the page explains.
    if (route.name !== "issue" || event.type === "project.changed" || isShown(event.project_slug, event.issue_number)) viewVersion++;
    if (event.type === "comment.created" && event.kind === "review_request") {
      const { project_slug: slug, issue_number: number } = event;
      showToast(`New review on ${slug} #${number}`, { href: issueHref(slug, number) });
    }
  }

  function refreshAll() {
    projectsVersion++;
    viewVersion++;
  }

  function onChanged(updated?: Issue) {
    if (!updated) viewVersion++;
    // The user may have moved on while it was being saved.
    else if (isShown(updated.project_slug, updated.number)) issue = reuse(issue, updated);
  }

  const queryOf = (target: Route): IssueListQuery =>
    target.name === "issues" ? target.filter : target.name === "queue" ? { status: "review" } : {};
  /** The part of an address that the board can filter by. It doesn't know tabs, sorting, status on #/issues, or "none". */
  const filterOf = ({ tab: _tab, sort: _sort, status: _status, assignee, ...rest }: IssueListQuery): IssueFilter =>
    assignee === "human" || assignee === "agent" ? { ...rest, assignee } : rest;
  const serverFilterOf = (target: Route): IssueFilter =>
    target.name === "queue" ? { status: "review" } : filterOf(queryOf(target));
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
    if (route.name === "issue") {
      page = `#${route.number}`;
      if (issue?.project_slug === route.projectSlug && issue?.number === route.number) page += ` ${issue.title}`;
    } else if (route.name === "new_issue") page = "New issue";
    else if (route.name === "project_settings") page = project ? `Settings of ${project.name}` : "Project settings";
    else if (route.name === "settings") page = "Settings";
    else if (route.name === "guide") page = "User guide";
    else if (route.name !== "not_found") page = listHeading;
    const waiting = projects.reduce((sum, p) => sum + p.counts.review, 0);
    return `${waiting ? `(${waiting}) ` : ""}${page ? `${page} · ` : ""}Review board`;
  });

  // Keep the list mounted when only client-side controls or the search text change, so focus stays put.
  const shownList = $derived(list && (list.route === route || sameListQuery(list.route, route)) ? list : null);
  function sameListQuery(a: Route, b: Route): boolean {
    if (a.name === "queue" && b.name === "queue") return true;
    if (a.name !== "issues" || b.name !== "issues") return false;
    return filterKey(a.filter, false) === filterKey(b.filter, false);
  }
  // Names the search that these results are for, not the one still loading.
  const emptyText = $derived.by(() => {
    if (route.name === "queue") return "Nothing to review.";
    const q = shownList && queryOf(shownList.route).q;
    return q ? `No issues match “${q}”.` : "No issues found.";
  });
  const widePage = $derived(route.name === "issue" || route.name === "new_issue");

  // A file dropped beside the comment box would replace the page, and lose the text on it.
  function onStrayDrag(event: DragEvent) {
    if (event.defaultPrevented || !event.dataTransfer?.types.includes("Files")) return;
    event.preventDefault();
    event.dataTransfer.dropEffect = "none";
  }

  function onGlobalKey(event: KeyboardEvent) {
    const bridge = getWebViewBridge();
    if (bridge && (event.ctrlKey || event.metaKey) && !event.altKey) {
      if (event.key === "+" || event.key === "=" || event.code === "Equal" || event.code === "NumpadAdd") {
        event.preventDefault();
        bridge.postMessage("zoom:in");
        return;
      }
      if (event.key === "-" || event.key === "_" || event.code === "Minus" || event.code === "NumpadSubtract") {
        event.preventDefault();
        bridge.postMessage("zoom:out");
        return;
      }
      if (event.key === "0" || event.code === "Digit0" || event.code === "Numpad0") {
        event.preventDefault();
        bridge.postMessage("zoom:reset");
        return;
      }
    }
    if (bridge && event.altKey && !event.ctrlKey && !event.metaKey && !event.shiftKey) {
      if (event.key === "ArrowLeft") {
        event.preventDefault();
        history.back();
        return;
      }
      if (event.key === "ArrowRight") {
        event.preventDefault();
        history.forward();
        return;
      }
    }
    if (bridge && !event.ctrlKey && !event.metaKey && !event.altKey) {
      if (event.key === "BrowserBack") {
        event.preventDefault();
        history.back();
        return;
      }
      if (event.key === "BrowserForward") {
        event.preventDefault();
        history.forward();
        return;
      }
    }
    if (route.name === "issues" || !isPageKey(event, "/")) return;
    event.preventDefault();
    focusSearch = true;
    const pid =
      projectId ??
      (route.name === "issue" && issue?.project_slug === route.projectSlug && issue?.number === route.number
        ? issue.project_id
        : route.name === "new_issue"
          ? route.projectId
          : undefined);
    location.hash = issuesHref(pid ? { project_id: pid } : {});
  }
  function getWebViewBridge(): { postMessage: (msg: string) => void } | undefined {
    const w = window as { chrome?: { webview?: { postMessage?: (msg: string) => void } } };
    return typeof w.chrome?.webview?.postMessage === "function" ? (w.chrome.webview as { postMessage: (msg: string) => void }) : undefined;
  }
  const standalone = $derived(typeof window !== "undefined" && Boolean(getWebViewBridge()));

  function onWindowClick(event: MouseEvent) {
    if (event.defaultPrevented || event.button !== 0) return;
    const bridge = getWebViewBridge();
    if (!bridge || !(event.target instanceof Element)) return;
    const link = event.target.closest<HTMLAnchorElement>("a[href]");
    if (!link) return;
    let url: URL;
    try {
      url = new URL(link.href, location.href);
    } catch {
      return;
    }
    // The window has no tabs, so a page that wants one opens in the browser too.
    const leaves = url.origin !== location.origin || link.target === "_blank";
    if ((url.protocol === "http:" || url.protocol === "https:") && leaves) {
      event.preventDefault();
      bridge.postMessage(`open-external:${url.href}`);
    }
  }
  $effect(() => {
    const bridge = getWebViewBridge();
    if (!bridge) return;
    const w = window as { _wails?: { handlePlatformFileDrop?: (files: string[], x: number, y: number) => void } };
    w._wails ??= {};
    w._wails.handlePlatformFileDrop = (files: string[]) => {
      window.dispatchEvent(new CustomEvent("ilgampan:oversize-paths", { detail: files }));
    };
    bridge.postMessage("wails:runtime:ready");
  });
</script>

<svelte:window
  ondragover={onStrayDrag}
  ondrop={onStrayDrag}
  onkeydown={onGlobalKey}
  onclick={onWindowClick}
/>

<svelte:head><title>{title}</title></svelte:head>

{#if standalone}
  <StandaloneNav />
{/if}

<div class={["flex flex-col md:flex-row", standalone ? "min-h-[calc(100vh-2.25rem)]" : "min-h-screen"]}>
  <aside class="shrink-0 border-b border-line bg-surface p-3 md:w-60 md:border-r md:border-b-0">
    <Sidebar {projects} {route} onChanged={() => projectsVersion++} />
  </aside>

  <!-- While the message shows, the issue's status bar, which also sticks to the top, sits below it. -->
  <main
    class={[
      "flex min-w-0 flex-1 flex-col px-4 pb-4 md:px-6",
      standalone && !stopped && "[&_.status-bar]:top-9",
      stopped && (standalone ? "stopped [&_.status-bar]:top-16" : "stopped [&_.status-bar]:top-7"),
    ]}
  >
    <!-- Always here, with room of its own: screen readers then announce the message, and nothing
         moves when it appears. -->
    <div class={["pointer-events-none sticky z-30 -mx-4 h-7 md:-mx-6", standalone ? "top-9" : "top-0"]} role="status">
      {#if stopped}
        <p
          class="pointer-events-auto flex min-h-full items-center justify-center border-b border-fail bg-fail-soft px-4 text-center font-medium text-fail"
        >
          Can't reach the board. Unposted text is kept.
        </p>
      {/if}
    </div>

    <div class={["mx-auto w-full", widePage ? "max-w-6xl" : "max-w-5xl"]}>
      {#if failure?.route === route}
        <p class="mb-4 rounded-md border border-fail bg-fail-soft px-3 py-2 text-fail" role="alert">
          {#if failure.missing && route.name === "issue"}
            Issue #{route.number} doesn't exist. It may have been deleted.
            <a class="underline" href="#/issues">Show all issues</a>
          {:else}
            {failure.message}
          {/if}
        </p>
      {/if}

      {#if route.name === "not_found"}
        <p>This page doesn't exist. <a class="text-accent hover:underline" href="#/">Go to your reviews</a></p>
      {:else if route.name === "issue"}
        {#if issue?.project_slug === route.projectSlug && issue?.number === route.number}
          <!-- Keyed by id, so a live update keeps a half-written comment. -->
          {#key issue.id}
            <IssueDetail
              {issue}
              focusCommentId={route.commentId}
              {onChanged}
              onDeleted={() => {
                const pid = issue?.project_id;
                projectsVersion++;
                location.hash = issuesHref(pid ? { project_id: pid } : {});
              }}
            >
              {#snippet sidebarExtra()}
                {#if issue}
                  <IssueMentionedIn refs={issue.mentioned_in} />
                {/if}
              {/snippet}
            </IssueDetail>
          {/key}
        {:else if failure?.route !== route}
          <p class="text-muted">Loading…</p>
        {/if}
      {:else if route.name === "new_issue"}
        <h1 class="mb-3 text-lg font-semibold">New issue</h1>
        <!-- The form chooses the project when it opens, so it needs them all. -->
        {#if projectsLoaded}
          {#key route.projectId}
            <NewIssuePage
              {projects}
              initialProjectId={route.projectId}
              onCreated={(created) => {
                projectsVersion++;
                location.hash = issueHref(created.project_slug, created.number);
              }}
              onCancel={() => (location.hash = issuesHref({ project_id: route.name === "new_issue" ? route.projectId : undefined }))}
            />
          {/key}
        {:else}
          <p class="text-muted">Loading…</p>
        {/if}
      {:else if route.name === "settings"}
        <GlobalSettings />
      {:else if route.name === "guide"}
        <UserGuide />
      {:else if route.name === "project_settings"}
        {#if project}
          {#key project.id}
            <ProjectSettings
              {project}
              onChanged={() => projectsVersion++}
              onDeleted={() => {
                projectsVersion++;
                location.hash = issuesHref();
              }}
            />
          {/key}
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
          {focusSearch}
          onSearchFocused={() => (focusSearch = false)}
        />
      {:else if failure?.route !== route}
        <p class="text-muted">Loading…</p>
      {/if}
    </div>
    <div class={["mx-auto mt-auto w-full", widePage ? "max-w-6xl" : "max-w-5xl"]}><Footer /></div>
  </main>
</div>

<Toasts />

<style>
  /* Keeps the focus, and whatever is scrolled to, out from under both bars. */
  :global(html:has(.stopped .status-bar)) {
    scroll-padding-top: 6rem;
  }
</style>
