<script lang="ts">
  import { untrack } from "svelte";
  import { ApiError, createIssue } from "../lib/api";
  import type { IssueDetail, Project } from "../lib/types";
  import { buttonClass, inputClass, primaryClass, splitLabels } from "./IssueListShared";

  interface Props {
    projects: Project[];
    /** Chosen at the start. */
    projectId?: number;
    onCreated: (issue: IssueDetail) => void;
    onCancel: () => void;
  }
  let { projects, projectId, onCreated, onCancel }: Props = $props();

  const uid = $props.id();
  let chosen = $state(untrack(() => projectId ?? (projects.length === 1 ? projects[0].id : undefined)));
  let title = $state("");
  let body = $state("");
  let labels = $state("");
  let repoRef = $state("");
  let error = $state("");
  let saving = $state(false);
  const ready = $derived(chosen !== undefined && title.trim() !== "" && !saving);

  async function submit() {
    if (!ready || chosen === undefined) return;
    saving = true;
    error = "";
    try {
      const input = { project_id: chosen, title: title.trim(), body, labels: splitLabels(labels), repo_ref: repoRef.trim() };
      onCreated(await createIssue(input));
    } catch (err) {
      error = err instanceof ApiError ? err.message : "The issue couldn't be created.";
    } finally {
      saving = false;
    }
  }

  function onkeydown(event: KeyboardEvent) {
    if (event.key !== "Enter" || !(event.ctrlKey || event.metaKey) || event.isComposing) return;
    event.preventDefault();
    void submit();
  }
</script>

<form
  class="mb-4 grid gap-3 rounded-md border border-line bg-surface p-3 sm:grid-cols-2"
  aria-label="New issue"
  onsubmit={(event) => {
    event.preventDefault();
    void submit();
  }}
>
  <p class="text-muted sm:col-span-2">Ask an agent to do something. It sees the issue when it next checks the board.</p>
  <div class="sm:col-span-2">
    <label class="mb-1 block font-medium" for="{uid}-title">Title</label>
    <input id="{uid}-title" class={inputClass} bind:value={title} {@attach (el) => el.focus()} />
  </div>
  <div class="sm:col-span-2">
    <label class="mb-1 block font-medium" for="{uid}-body">Description (Markdown, optional)</label>
    <textarea id="{uid}-body" class={[inputClass, "min-h-24"]} bind:value={body} {onkeydown}></textarea>
  </div>
  <div class="sm:col-span-2">
    <label class="mb-1 block font-medium" for="{uid}-project">Project</label>
    <select id="{uid}-project" class={inputClass} bind:value={chosen}>
      <option value={undefined} disabled>{projects.length ? "Choose a project" : "Create a project first"}</option>
      {#each projects as project (project.id)}<option value={project.id}>{project.name}</option>{/each}
    </select>
  </div>
  <div>
    <label class="mb-1 block font-medium" for="{uid}-labels">Labels (separated by commas)</label>
    <input id="{uid}-labels" class={inputClass} bind:value={labels} placeholder="audio, dsp" />
  </div>
  <div>
    <label class="mb-1 block font-medium" for="{uid}-ref">Branch or commit</label>
    <input id="{uid}-ref" class={[inputClass, "font-mono"]} bind:value={repoRef} />
  </div>
  {#if error}<p class="text-fail sm:col-span-2" role="alert">{error}</p>{/if}
  <div class="flex justify-end gap-2 sm:col-span-2">
    <button type="button" class={buttonClass} onclick={onCancel}>Cancel</button>
    <button class={primaryClass} disabled={!ready}>{saving ? "Creating…" : "Create issue"}</button>
  </div>
</form>
