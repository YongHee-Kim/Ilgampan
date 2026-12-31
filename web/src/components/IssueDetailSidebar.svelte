<script lang="ts">
  // Everything about an issue except its texts.
  import { tick, type Snippet } from "svelte";
  import { ApiError, listLabels, updateIssue } from "../lib/api";
  import { ASSIGNEE_TEXT } from "../lib/labels";
  import { issuesHref, projectSettingsHref } from "../lib/router.svelte";
  import type { Assignee, IssueDetail, IssuePatch, Label } from "../lib/types";
  import IssueDetailDelete from "./IssueDetailDelete.svelte";
  import IssueDetailField from "./IssueDetailField.svelte";
  import IssueListLabel from "./IssueListLabel.svelte";
  import { linkButtonClass, STATUS_TEXT, STATUSES } from "./IssueListShared";
  import LabelPicker from "./LabelPicker.svelte";

  interface Props {
    issue: IssueDetail;
    onChanged: (updated: IssueDetail) => void;
    onDeleted?: () => void;
    /** Shown after the other details. */
    extra?: Snippet;
  }
  let { issue, onChanged, onDeleted, extra }: Props = $props();

  type Choice = "assignee" | "status";
  const ASSIGNEES: readonly Assignee[] = ["agent", "human", ""];
  const headingClass = "text-xs font-medium text-muted";

  const messageOf = (err: unknown, otherwise: string) => (err instanceof ApiError ? err.message : otherwise);
  const change = async (patch: IssuePatch) => onChanged(await updateIssue(issue.id, patch));

  // Assignee and status

  let saving = $state<Partial<Record<Choice, boolean>>>({});
  let errors = $state<Partial<Record<Choice, string>>>({});
  const assignees = ASSIGNEES.map((value) => ({ value, text: ASSIGNEE_TEXT[value] }));
  // Only an agent can start a new review, but the user can reopen an existing one.
  const hasReview = $derived(issue.comments.some((c) => c.kind === "review_request"));
  const statuses = $derived(
    STATUSES.filter((s) => s !== "review" || hasReview).map((value) => ({ value, text: STATUS_TEXT[value] })),
  );

  async function choose(field: Choice, select: HTMLSelectElement) {
    saving[field] = true;
    errors[field] = "";
    try {
      await change({ [field]: select.value });
    } catch (err) {
      errors[field] = messageOf(err, `The ${field} couldn't be changed.`);
      select.value = issue[field];
    } finally {
      saving[field] = false;
    }
    await tick();
    // The browser takes the focus away from a field that is disabled.
    if (document.activeElement === document.body) select.focus({ preventScroll: true });
  }

  // Labels

  let picking = $state(false);
  let labels = $state.raw<Label[] | null>(null);
  let loadError = $state("");
  let labelError = $state("");
  let attempt = $state(0);
  /** The names that are being saved. */
  let wanted = $state.raw<string[] | null>(null);
  let editLabels: HTMLButtonElement;
  const projectId = $derived(issue.project_id);
  const chosen = $derived(wanted ?? issue.labels.map((l) => l.name));

  $effect(() => {
    if (!picking) return;
    void attempt;
    const abort = new AbortController();
    loadError = "";
    listLabels(projectId, abort.signal).then(
      (result) => {
        if (!abort.signal.aborted) labels = result;
      },
      (err) => {
        if (!abort.signal.aborted) loadError = messageOf(err, "The labels couldn't be loaded.");
      },
    );
    return () => abort.abort();
  });

  /** Saves one list at a time, so that quick clicks can't overtake each other. The last one counts. */
  async function saveLabels(names: string[]) {
    // The picker leaves out what it doesn't know, such as a label that was made after it opened.
    const unknown = chosen.filter((name) => !labels?.some((l) => l.name === name));
    const running = wanted !== null;
    wanted = [...names, ...unknown];
    if (running) return;
    labelError = "";
    try {
      for (let sent: string[] | null = null; sent !== wanted; ) {
        sent = wanted;
        await change({ labels: sent });
      }
    } catch (err) {
      labelError = messageOf(err, "The labels couldn't be changed.");
    } finally {
      wanted = null;
    }
  }

  function closePicker() {
    picking = false;
    labelError = "";
    editLabels.focus();
  }

  function onPickerKey(event: KeyboardEvent) {
    if (event.key !== "Escape" || event.isComposing || event.defaultPrevented) return;
    event.preventDefault();
    closePicker();
  }

  let deleting = $state(false);
</script>

{#snippet choice(field: Choice, name: string, options: { value: string; text: string }[])}
  <div>
    <label class="flex flex-col gap-1">
      <span class={headingClass}>{name}</span>
      <select
        class="w-full rounded-md border border-control bg-canvas px-2 py-1"
        value={issue[field]}
        disabled={saving[field]}
        onchange={(event) => choose(field, event.currentTarget)}
      >
        {#each options as { value, text } (value)}<option {value}>{text}</option>{/each}
      </select>
    </label>
    {#if errors[field]}<p class="mt-1 text-fail" role="alert">{errors[field]}</p>{/if}
  </div>
{/snippet}

<aside class="grid grid-cols-2 content-start gap-x-6 gap-y-4 lg:grid-cols-1" aria-label="Details">
  {@render choice("status", "Status", statuses)}
  {@render choice("assignee", "Assignee", assignees)}

  <div class="col-span-full flex flex-col gap-1">
    <div class="flex items-baseline justify-between gap-2">
      <span class={headingClass}>Labels</span>
      <button
        type="button"
        class={[linkButtonClass, "text-xs"]}
        aria-label={picking ? "Done editing labels" : "Edit labels"}
        aria-expanded={picking}
        bind:this={editLabels}
        onclick={() => (picking ? closePicker() : (picking = true))}>{picking ? "Done" : "Edit"}</button
      >
    </div>
    <div class="flex flex-wrap items-center gap-1">
      {#each issue.labels as label (label.name)}
        <IssueListLabel {label} filter={{ project_id: issue.project_id }} />
      {:else}
        <span class="text-muted">None</span>
      {/each}
    </div>
    {#if picking}
      <div class="mt-1 flex flex-col gap-2" role="presentation" onkeydown={onPickerKey}>
        {#if loadError}
          <p class="text-fail" role="alert">{loadError}</p>
          <button type="button" class={[linkButtonClass, "self-start"]} onclick={() => attempt++}>Try again</button>
        {:else if labels}
          <div {@attach (el) => el.querySelector("input")?.focus()}>
            <LabelPicker {labels} selected={chosen} onChange={saveLabels} />
          </div>
          <a class="self-start text-xs text-accent hover:underline" href={projectSettingsHref(issue.project_id)}>Manage labels</a>
        {:else}
          <p class="text-muted" role="status">Loading labels…</p>
        {/if}
        {#if labelError}<p class="text-fail" role="alert">{labelError}</p>{/if}
      </div>
    {/if}
  </div>

  <div class="flex min-w-0 flex-col gap-1">
    <span class={headingClass}>Project</span>
    <a class="self-start break-words text-accent hover:underline" href={issuesHref({ project_id: issue.project_id })}>
      {issue.project_slug}
    </a>
  </div>

  <div class="flex min-w-0 flex-col gap-1">
    <span class={headingClass}>Branch or commit</span>
    <IssueDetailField name="branch or commit" value={issue.repo_ref} save={(text) => change({ repo_ref: text.trim() })}>
      {#if issue.repo_ref}<span class="font-mono text-xs break-all">{issue.repo_ref}</span>
      {:else}<span class="text-muted">None</span>{/if}
    </IssueDetailField>
  </div>

  {#if extra}<div class="col-span-full min-w-0">{@render extra()}</div>{/if}

  <div class="col-span-full border-t border-line pt-3">
    <button type="button" class="rounded-sm text-fail hover:underline" onclick={() => (deleting = true)}>Delete issue</button>
  </div>
</aside>

{#if deleting}
  <IssueDetailDelete
    {issue}
    onCancel={() => (deleting = false)}
    onDeleted={() => {
      deleting = false;
      onDeleted?.();
    }}
  />
{/if}
