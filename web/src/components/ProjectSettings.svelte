<script lang="ts">
  import { ApiError, updateProject } from "../lib/api";
  import { issuesHref } from "../lib/router.svelte";
  import type { Project } from "../lib/types";
  import { buttonClass, inputClass, plural, primaryClass } from "./IssueListShared";
  import ProjectSettingsLabels from "./ProjectSettingsLabels.svelte";
  import SidebarDeleteProject from "./SidebarDeleteProject.svelte";

  interface Props {
    project: Project;
    /** Call after the project or one of its labels was changed. */
    onChanged: () => void;
    onDeleted: () => void;
  }
  let { project, onChanged, onDeleted }: Props = $props();

  const uid = $props.id();
  // Two steps each, so that a live update that brings the same text leaves what is being typed alone.
  const savedName = $derived(project.name);
  const savedTag = $derived(project.repo_tag);
  let name = $derived(savedName);
  let repoTag = $derived(savedTag);
  let error = $state("");
  let notice = $state("");
  let saving = $state(false);
  let deleting = $state(false);
  const total = $derived(Object.values(project.counts).reduce((sum, n) => sum + n, 0));

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    if (saving || !name.trim()) return;
    saving = true;
    error = notice = "";
    try {
      const updated = await updateProject(project.id, { name: name.trim(), repo_tag: repoTag.trim() });
      name = updated.name;
      repoTag = updated.repo_tag;
      notice = "Saved.";
      onChanged();
    } catch (err) {
      error = err instanceof ApiError ? err.message : "The project couldn't be saved.";
    } finally {
      saving = false;
    }
  }
</script>

<div class="mb-4">
  <h1 class="text-lg font-semibold break-words">Settings of {project.name}</h1>
  <a class="text-accent hover:underline" href={issuesHref({ project_id: project.id })}>Back to its issues</a>
</div>

<section class="mb-8" aria-labelledby="{uid}-general">
  <h2 id="{uid}-general" class="mb-2 border-b border-line pb-1 text-base font-semibold">General</h2>
  <form class="flex max-w-xl flex-col gap-3" aria-label="General" onsubmit={submit} oninput={() => (error = notice = "")}>
    <div>
      <label class="mb-1 block font-medium" for="{uid}-name">Name</label>
      <input id="{uid}-name" class={inputClass} readonly={saving} bind:value={name} />
    </div>
    <div>
      <label class="mb-1 block font-medium" for="{uid}-tag">Repository (optional)</label>
      <input
        id="{uid}-tag"
        class={[inputClass, "font-mono"]}
        aria-describedby="{uid}-tag-hint"
        readonly={saving}
        bind:value={repoTag}
      />
      <p id="{uid}-tag-hint" class="mt-0.5 text-xs text-muted">
        A web address opens in your browser; a local folder path (such as <span class="font-mono">E:\Projects\myapp</span>) opens in File Explorer.
      </p>
    </div>
    <div>
      <label class="mb-1 block font-medium" for="{uid}-slug">Slug</label>
      <input
        id="{uid}-slug"
        class={[inputClass, "bg-surface font-mono text-muted"]}
        aria-describedby="{uid}-slug-hint"
        readonly
        value={project.slug}
      />
      <p id="{uid}-slug-hint" class="mt-0.5 text-xs text-muted">It can't be changed, because agents use it to find the project.</p>
    </div>
    {#if error}<p class="text-fail" role="alert">{error}</p>{/if}
    <div class="flex items-center gap-3">
      <button class={primaryClass} disabled={saving || !name.trim()}>{saving ? "Saving…" : "Save"}</button>
      <!-- Always here, so that screen readers announce it. -->
      <p class="text-pass" role="status">{notice}</p>
    </div>
  </form>
</section>

<ProjectSettingsLabels {project} {onChanged} />

<section class="rounded-md border border-fail p-3" aria-labelledby="{uid}-danger">
  <h2 id="{uid}-danger" class="mb-1 text-base font-semibold text-fail">Danger zone</h2>
  <div class="flex flex-wrap items-center justify-between gap-2">
    <p>Deletes the project{total ? ` with its ${plural(total, "issue")}` : ""}. You can't undo this.</p>
    <button class={[buttonClass, "text-fail"]} aria-haspopup="dialog" onclick={() => (deleting = true)}>Delete project…</button>
  </div>
</section>

{#if deleting}
  <SidebarDeleteProject
    {project}
    onDeleted={() => {
      deleting = false;
      onDeleted();
    }}
    onCancel={() => (deleting = false)}
  />
{/if}
