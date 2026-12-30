<script lang="ts">
  import { untrack } from "svelte";
  import { ApiError, createIssue, listLabels } from "../lib/api";
  import { temporaryDraft } from "../lib/drafts.svelte";
  import { ASSIGNEE_TEXT } from "../lib/labels";
  import { newIssueDraft, rewriteUploadRefs } from "../lib/new-issue-draft.svelte";
  import type { Assignee, Attachment, IssueDetail, Label, MediaType, NewIssue, Project } from "../lib/types";
  import IssueListLabel from "./IssueListLabel.svelte";
  import { buttonClass, inputClass, primaryClass } from "./IssueListShared";
  import LabelPicker from "./LabelPicker.svelte";
  import MarkdownEditor from "./MarkdownEditor.svelte";
  import { isPicture, type UploadTarget } from "./MarkdownEditorUploads";

  interface Props {
    projects: Project[];
    initialProjectId?: number;
    onCreated: (issue: IssueDetail) => void;
    onCancel: () => void;
  }
  let { projects, initialProjectId, onCreated, onCancel }: Props = $props();

  interface StagedFile {
    id: number;
    file: File;
    objectUrl: string;
  }

  const ASSIGNEE_OPTIONS: readonly Assignee[] = ["agent", "human", ""];
  const uid = $props.id();

  function pickInitialProject(list: readonly Project[], initial?: number, saved?: number): number | undefined {
    if (initial !== undefined && list.some((p) => p.id === initial)) return initial;
    if (saved !== undefined && list.some((p) => p.id === saved)) return saved;
    if (list.length === 1) return list[0].id;
    return undefined;
  }

  let chosenProjectId = $state<number | undefined>(
    untrack(() => pickInitialProject(projects, initialProjectId, newIssueDraft.projectId)),
  );
  let title = $state(untrack(() => newIssueDraft.title));
  let selectedLabels = $state<string[]>(untrack(() => [...newIssueDraft.labels]));
  let assignee = $state<Assignee>(untrack(() => newIssueDraft.assignee));
  let repoRef = $state(untrack(() => newIssueDraft.repoRef));

  const editorDraft = temporaryDraft(untrack(() => newIssueDraft.body));

  let availableLabels = $state.raw<Label[]>([]);
  let labelsLoading = $state(false);
  let labelsError = $state("");
  let error = $state("");
  let saving = $state(false);

  // Staged local files keyed by synthetic attachment id (`upload:<id>`).
  let nextStagedId = 1;
  const stagedFiles = new Map<number, StagedFile>();
  const seenFileIds = new Set<number>();
  const removedStagedIds = new Set<number>();
  let localImages = $state.raw<ReadonlyMap<string, string>>(new Map());

  const chosenProject = $derived(projects.find((p) => p.id === chosenProjectId));
  const chosenLabelObjects = $derived(availableLabels.filter((l) => selectedLabels.includes(l.name)));
  const hasDraft = $derived(
    title.trim() !== "" ||
      editorDraft.text.trim() !== "" ||
      selectedLabels.length > 0 ||
      assignee !== "agent" ||
      repoRef.trim() !== "" ||
      editorDraft.files.length > 0,
  );
  const ready = $derived(chosenProjectId !== undefined && title.trim() !== "" && !saving && editorDraft.uploads.length === 0);

  function mediaTypeOf(file: File): MediaType {
    if (isPicture(file)) return "image";
    if (/\.(?:mp4|webm|mov)$/i.test(file.name)) return "video";
    if (/\.(?:wav|mp3|ogg|flac|m4a)$/i.test(file.name)) return "audio";
    return "other";
  }

  function toStagedAttachment(id: number, file: File, objectUrl: string): Attachment {
    const ext = /\.[^.]+$/.exec(file.name)?.[0].toLowerCase() ?? "";
    return {
      id,
      comment_id: null,
      set: "",
      version: "",
      filename: file.name,
      ext,
      mime_type: file.type || "application/octet-stream",
      size_bytes: file.size,
      media_type: mediaTypeOf(file),
      url: objectUrl || `upload:${id}`,
      created_at: new Date().toISOString(),
    };
  }

  function syncLocalImages() {
    const next = new Map<string, string>();
    for (const [id, entry] of stagedFiles) {
      if (isPicture(entry.file) && entry.objectUrl) next.set(`upload:${id}`, entry.objectUrl);
    }
    localImages = next;
  }

  function revokeUrl(url: string) {
    if (url.startsWith("blob:") && typeof URL.revokeObjectURL === "function") {
      URL.revokeObjectURL(url);
    }
  }

  function clearStagedFiles() {
    for (const entry of stagedFiles.values()) revokeUrl(entry.objectUrl);
    stagedFiles.clear();
    seenFileIds.clear();
    removedStagedIds.clear();
    for (const file of [...editorDraft.files]) editorDraft.removeFile(file.id);
    localImages = new Map();
  }

  const uploads: UploadTarget = {
    async send(file, signal) {
      if (signal.aborted) throw new DOMException("Aborted", "AbortError");
      const id = nextStagedId++;
      const objectUrl = typeof URL.createObjectURL === "function" ? URL.createObjectURL(file) : "";
      stagedFiles.set(id, { id, file, objectUrl });
      syncLocalImages();
      return toStagedAttachment(id, file, objectUrl);
    },
    address: (file) => `upload:${file.id}`,
  };

  // Sync editor body changes into the persistent new-issue draft.
  $effect(() => {
    const settled = editorDraft.textWith(() => "");
    if (settled !== newIssueDraft.body) {
      newIssueDraft.body = settled;
      if (chosenProjectId !== undefined && newIssueDraft.projectId === undefined) {
        newIssueDraft.projectId = chosenProjectId;
      }
    }
  });

  // Clean up object URLs and mark staged ids removed when a file is removed from the editor list.
  $effect(() => {
    const activeIds = new Set(editorDraft.files.map((f) => f.id));
    for (const id of activeIds) seenFileIds.add(id);
    let changed = false;
    for (const [id, entry] of stagedFiles) {
      if (seenFileIds.has(id) && !activeIds.has(id)) {
        revokeUrl(entry.objectUrl);
        stagedFiles.delete(id);
        seenFileIds.delete(id);
        removedStagedIds.add(id);
        changed = true;
      }
    }
    if (changed) syncLocalImages();
  });

  // Revoke any remaining staged object URLs on unmount.
  $effect(() => () => {
    for (const entry of stagedFiles.values()) revokeUrl(entry.objectUrl);
    stagedFiles.clear();
  });

  // Reload labels whenever the chosen project changes, pruning selected labels absent from the new project.
  $effect(() => {
    const pid = chosenProjectId;
    if (pid === undefined) {
      availableLabels = [];
      labelsLoading = false;
      labelsError = "";
      return;
    }
    const abort = new AbortController();
    labelsLoading = true;
    labelsError = "";
    listLabels(pid, abort.signal).then(
      (loaded) => {
        if (abort.signal.aborted) return;
        availableLabels = loaded;
        labelsLoading = false;
        const valid = new Set(loaded.map((l) => l.name));
        const pruned = selectedLabels.filter((name) => valid.has(name));
        if (pruned.length !== selectedLabels.length) {
          selectedLabels = pruned;
          newIssueDraft.labels = pruned;
        }
      },
      (err) => {
        if (abort.signal.aborted) return;
        availableLabels = [];
        labelsLoading = false;
        labelsError = err instanceof ApiError ? err.message : "Could not load labels.";
      },
    );
    return () => abort.abort();
  });

  function onProjectChange(value: string) {
    const id = value ? Number(value) : undefined;
    chosenProjectId = id;
    newIssueDraft.projectId = id;
  }

  function onTitleInput(value: string) {
    title = value;
    newIssueDraft.title = value;
    if (chosenProjectId !== undefined && newIssueDraft.projectId === undefined) {
      newIssueDraft.projectId = chosenProjectId;
    }
  }

  function onLabelsChange(names: string[]) {
    selectedLabels = names;
    newIssueDraft.labels = names;
    if (chosenProjectId !== undefined && newIssueDraft.projectId === undefined) {
      newIssueDraft.projectId = chosenProjectId;
    }
  }

  function onAssigneeChange(value: Assignee) {
    assignee = value;
    newIssueDraft.assignee = value;
    if (chosenProjectId !== undefined && newIssueDraft.projectId === undefined) {
      newIssueDraft.projectId = chosenProjectId;
    }
  }

  function onRepoRefInput(value: string) {
    repoRef = value;
    newIssueDraft.repoRef = value;
    if (chosenProjectId !== undefined && newIssueDraft.projectId === undefined) {
      newIssueDraft.projectId = chosenProjectId;
    }
  }

  function discard() {
    newIssueDraft.clear();
    clearStagedFiles();
    editorDraft.text = "";
    title = "";
    selectedLabels = [];
    assignee = "agent";
    repoRef = "";
    error = "";
    chosenProjectId = pickInitialProject(projects, initialProjectId, undefined);
  }

  async function submit() {
    if (!ready || chosenProjectId === undefined) return;
    saving = true;
    editorDraft.busy = true;
    error = "";
    try {
      const remaining = editorDraft.files
        .map((a) => stagedFiles.get(a.id))
        .filter((entry): entry is StagedFile => entry !== undefined);
      const oldToNew = new Map<number, number>();
      remaining.forEach((entry, i) => oldToNew.set(entry.id, i + 1));

      const rawBody = editorDraft.snapshot.text;
      const body =
        remaining.length || removedStagedIds.size ? rewriteUploadRefs(rawBody, oldToNew, removedStagedIds) : rawBody;
      const files = remaining.map((entry) => entry.file);

      const input: NewIssue = {
        project_id: chosenProjectId,
        title: title.trim(),
        body,
        labels: selectedLabels,
        assignee,
        repo_ref: repoRef.trim(),
      };
      const created = await createIssue(input, files);
      newIssueDraft.clear();
      clearStagedFiles();
      editorDraft.text = "";
      onCreated(created);
    } catch (err) {
      error = err instanceof ApiError ? err.message : "The issue couldn't be created.";
    } finally {
      saving = false;
      editorDraft.busy = false;
    }
  }

  function onFieldKeydown(event: KeyboardEvent) {
    if (event.key !== "Enter" || !(event.ctrlKey || event.metaKey) || event.isComposing) return;
    event.preventDefault();
    void submit();
  }
</script>

<form
  class="space-y-4"
  aria-label="New issue"
  onsubmit={(event) => {
    event.preventDefault();
    void submit();
  }}
>
  <div class="grid gap-6 lg:grid-cols-[minmax(0,1fr)_18rem]">
    <!-- Main column -->
    <div class="min-w-0 space-y-4">
      <div>
        <label class="mb-1 block font-medium" for="{uid}-project">Project</label>
        <select
          id="{uid}-project"
          class={inputClass}
          value={chosenProjectId === undefined ? "" : String(chosenProjectId)}
          disabled={saving}
          onchange={(event) => onProjectChange(event.currentTarget.value)}
        >
          <option value="" disabled>{projects.length ? "Choose a project" : "Create a project first"}</option>
          {#each projects as project (project.id)}
            <option value={String(project.id)}>{project.name}</option>
          {/each}
        </select>
      </div>

      <div>
        <label class="mb-1 block font-medium" for="{uid}-title">Title</label>
        <input
          id="{uid}-title"
          class={inputClass}
          placeholder="Short summary of the issue"
          disabled={saving}
          value={title}
          oninput={(event) => onTitleInput(event.currentTarget.value)}
          onkeydown={onFieldKeydown}
        />
      </div>

      <div>
        <p class="mb-1 font-medium">Description</p>
        <MarkdownEditor
          draft={editorDraft}
          label="Description"
          placeholder="Add details, steps, or #references (Markdown, optional)"
          {uploads}
          projectId={chosenProjectId}
          projectSlug={chosenProject?.slug}
          {localImages}
          onSubmit={() => void submit()}
        />
      </div>

      {#if error}
        <p class="rounded-md border border-fail bg-fail-soft px-3 py-2 text-fail" role="alert">{error}</p>
      {/if}

      <div class="flex flex-wrap items-center justify-end gap-2 border-t border-line pt-3">
        {#if hasDraft}
          <button type="button" class={[buttonClass, "mr-auto"]} disabled={saving} onclick={discard}>
            Discard draft
          </button>
        {/if}
        <button type="button" class={buttonClass} disabled={saving} onclick={onCancel}>Cancel</button>
        <button type="submit" class={primaryClass} disabled={!ready}>
          {saving ? "Creating…" : "Create issue"}
        </button>
      </div>
    </div>

    <!-- Right side column -->
    <aside class="min-w-0 space-y-5 rounded-md border border-line bg-surface p-3 lg:self-start" aria-label="Issue details">
      <div>
        <label class="mb-1 block text-xs font-semibold tracking-wide text-muted uppercase" for="{uid}-assignee">
          Assignee
        </label>
        <select
          id="{uid}-assignee"
          class={inputClass}
          value={assignee}
          disabled={saving}
          onchange={(event) => onAssigneeChange(event.currentTarget.value as Assignee)}
        >
          {#each ASSIGNEE_OPTIONS as option (option)}
            <option value={option}>{ASSIGNEE_TEXT[option]}</option>
          {/each}
        </select>
      </div>

      <div>
        <p class="mb-1.5 text-xs font-semibold tracking-wide text-muted uppercase">Labels</p>
        {#if chosenLabelObjects.length}
          <div class="mb-2 flex flex-wrap gap-1">
            {#each chosenLabelObjects as item (item.id)}
              <IssueListLabel label={item} link={false} />
            {/each}
          </div>
        {/if}
        {#if chosenProjectId === undefined}
          <p class="text-xs text-muted">Choose a project to pick labels.</p>
        {:else if labelsLoading}
          <p class="text-xs text-muted">Loading labels…</p>
        {:else if labelsError}
          <p class="text-xs text-fail" role="alert">{labelsError}</p>
        {:else}
          <LabelPicker labels={availableLabels} selected={selectedLabels} onChange={onLabelsChange} disabled={saving} />
        {/if}
      </div>

      <div>
        <label class="mb-1 block text-xs font-semibold tracking-wide text-muted uppercase" for="{uid}-ref">
          Branch or commit
        </label>
        <input
          id="{uid}-ref"
          class={[inputClass, "font-mono"]}
          placeholder="Optional branch or commit"
          disabled={saving}
          value={repoRef}
          oninput={(event) => onRepoRefInput(event.currentTarget.value)}
          onkeydown={onFieldKeydown}
        />
      </div>
    </aside>
  </div>
</form>
