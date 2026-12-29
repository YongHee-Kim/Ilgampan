<script lang="ts">
  import { issuesHref, type Route } from "../lib/router.svelte";
  import type { Project } from "../lib/types";
  import { linkButtonClass, STATUS_TEXT, STATUSES } from "./IssueListShared";
  import KeyboardHelp from "./KeyboardHelp.svelte";
  import { isPageKey } from "./KeyboardHelpKeys";
  import SidebarDeleteProject from "./SidebarDeleteProject.svelte";
  import SidebarNewProject from "./SidebarNewProject.svelte";

  interface Props {
    projects: Project[];
    route: Route;
    /** Call after a project was added or deleted. */
    onChanged: () => void;
  }
  let { projects, route, onChanged }: Props = $props();

  let menuOpen = $state(false); // Narrow windows only
  let creating = $state(false);
  let helping = $state(false);
  let deletingId = $state<number | null>(null);

  const filter = $derived(route.name === "issues" ? route.filter : null);
  const inReview = $derived(projects.reduce((sum, p) => sum + p.counts.review, 0));
  const deleting = $derived(projects.find((p) => p.id === deletingId));

  $effect(() => {
    void route;
    menuOpen = false;
  });

  const linkClass = (active: boolean) => [
    "flex items-center justify-between gap-2 rounded-md px-2 py-1",
    active ? "bg-hover font-semibold" : "hover:bg-hover",
  ];
  const current = (active: boolean) => (active ? "page" : undefined);
</script>

<svelte:window
  onkeydown={(event) => {
    if (!isPageKey(event, "?")) return;
    event.preventDefault();
    helping = true;
  }}
/>

<nav aria-label="Main">
  <div class="flex items-center gap-2">
    <a class={[linkClass(route.name === "queue"), "flex-1"]} href="#/" aria-current={current(route.name === "queue")}>
      To review
      <span class={["rounded-full px-2 text-xs", inReview ? "bg-status-review-soft font-semibold text-status-review" : "text-muted"]}>
        {inReview}
      </span>
    </a>
    <button
      class="rounded-md border border-control px-2 py-1 md:hidden"
      aria-expanded={menuOpen}
      aria-controls="sidebar-menu"
      onclick={() => (menuOpen = !menuOpen)}>Menu</button
    >
  </div>

  <div id="sidebar-menu" class={["flex-col gap-0.5 pt-0.5 md:flex", menuOpen ? "flex" : "hidden"]}>
    <a
      class={linkClass(filter !== null && !filter.project_id)}
      href={issuesHref()}
      aria-current={current(filter !== null && !filter.project_id)}>All issues</a
    >

    <h2 class="mt-4 mb-0.5 px-2 text-xs font-semibold text-muted">Projects</h2>
    {#each projects as project (project.id)}
      {const active = $derived(filter?.project_id === project.id)}
      {const unfinished = $derived(project.counts.open + project.counts.in_progress + project.counts.review)}
      <a class={linkClass(active)} href={issuesHref({ project_id: project.id })} aria-current={current(active)}>
        <span class="min-w-0">
          <span class="block truncate" title={project.name}>{project.name}</span>
          {#if project.repo_tag}
            <span class="block truncate font-mono text-xs font-normal text-muted" title={project.repo_tag}>{project.repo_tag}</span>
          {/if}
        </span>
        <span class="text-xs font-normal text-muted" title={`${unfinished} not closed`}>{unfinished}</span>
      </a>
      {#if active}
        <button
          class="self-start rounded-sm px-2 text-xs text-muted hover:text-fail hover:underline"
          onclick={() => (deletingId = project.id)}>Delete project…</button
        >
      {/if}
    {:else}
      <p class="px-2 text-muted">None yet.</p>
    {/each}
    {#if creating}
      <SidebarNewProject
        onCreated={(project) => {
          creating = false;
          onChanged();
          location.hash = issuesHref({ project_id: project.id });
        }}
        onCancel={() => (creating = false)}
      />
    {:else}
      <button class={[linkButtonClass, "mt-1 self-start px-2"]} onclick={() => (creating = true)}>New project</button>
    {/if}

    <h2 class="mt-4 mb-0.5 px-2 text-xs font-semibold text-muted">Status</h2>
    {#each [undefined, ...STATUSES] as status (status)}
      {const active = $derived(filter !== null && filter.status === status)}
      <a class={linkClass(active)} href={issuesHref({ ...filter, status })} aria-current={active ? "true" : undefined}>
        {status ? STATUS_TEXT[status] : "Any status"}
      </a>
    {/each}

    <button
      class="mt-4 self-start rounded-sm px-2 text-xs text-muted hover:text-ink hover:underline"
      aria-haspopup="dialog"
      aria-keyshortcuts="?"
      onclick={() => (helping = true)}>Keyboard shortcuts</button
    >
  </div>
</nav>

{#if helping}<KeyboardHelp onClose={() => (helping = false)} />{/if}

{#if deleting}
  <SidebarDeleteProject
    project={deleting}
    onDeleted={() => {
      if (filter?.project_id === deletingId) location.hash = issuesHref();
      deletingId = null;
      onChanged();
    }}
    onCancel={() => (deletingId = null)}
  />
{/if}
