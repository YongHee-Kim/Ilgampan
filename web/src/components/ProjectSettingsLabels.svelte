<script lang="ts">
  import { tick } from "svelte";
  import { ApiError, createLabel, deleteLabel, listLabels, updateLabel } from "../lib/api";
  import { labelBadgeClass, labelStyle } from "../lib/labels";
  import type { Label, Project } from "../lib/types";
  import { buttonClass, dangerClass, inputClass, linkButtonClass, plural, primaryClass } from "./IssueListShared";

  interface Props {
    /** A new object after each change on the board, and then the labels are read again. */
    project: Project;
    /** Call after a label was added, changed or deleted. */
    onChanged: () => void;
  }
  let { project, onChanged }: Props = $props();

  interface Form {
    /** null for a new label. */
    id: number | null;
    name: string;
    colour: string;
    description: string;
    error: string;
    saving: boolean;
  }
  const COLOUR = /^#[0-9a-f]{6}$/i;
  const emptyForm = (): Form => ({ id: null, name: "", colour: "#ededed", description: "", error: "", saving: false });

  const uid = $props.id();
  let labels = $state.raw<Label[] | null>(null);
  let loadError = $state("");
  let version = $state(0);
  let creating = $state(emptyForm());
  let editing = $state<Form | null>(null);
  let deleting = $state<{ id: number; error: string; busy: boolean } | null>(null);
  let notice = $state("");

  $effect(() => {
    void version;
    const abort = new AbortController();
    listLabels(project.id, abort.signal).then(
      (result) => {
        if (abort.signal.aborted) return;
        labels = result;
        loadError = "";
      },
      (err) => {
        if (!abort.signal.aborted) loadError = messageOf(err, "The labels couldn't be loaded.");
      },
    );
    return () => abort.abort();
  });

  const messageOf = (err: unknown, fallback: string) => (err instanceof ApiError ? err.message : fallback);
  const edit = ({ id, name, colour, description }: Label): Form => ({ ...emptyForm(), id, name, colour, description });

  function changed(text: string) {
    notice = text;
    version++;
    onChanged();
  }

  /** The buttons of a row come back when its form closes, and the focus with them. */
  async function focus(id: string) {
    await tick();
    document.getElementById(`${uid}-${id}`)?.focus();
  }

  async function submit(form: Form) {
    if (form.saving || !form.name.trim()) return;
    notice = "";
    const input = { name: form.name.trim(), colour: form.colour.trim().toLowerCase(), description: form.description.trim() };
    if (!COLOUR.test(input.colour)) {
      form.error = "A colour is # and six hexadecimal digits, such as #d73a4a.";
      return;
    }
    form.saving = true;
    form.error = "";
    try {
      if (form.id === null) {
        const created = await createLabel(project.id, input);
        creating = emptyForm();
        changed(`Added “${created.name}”.`);
        void focus("new-name");
      } else {
        const updated = await updateLabel(form.id, input);
        // Shown at once, and in its place in the list when that is read again.
        labels = labels?.map((l) => (l.id === updated.id ? updated : l)) ?? null;
        changed(`Saved “${updated.name}”.`);
        // The user may have opened another one while it was being saved.
        if (editing?.id === updated.id) closeEdit();
      }
    } catch (err) {
      form.error = messageOf(err, "The label couldn't be saved.");
    } finally {
      form.saving = false;
    }
  }

  function closeEdit() {
    const id = editing?.id;
    editing = null;
    void focus(`edit-${id}`);
  }

  async function confirmDelete(label: Label) {
    const current = deleting;
    if (!current || current.busy) return;
    current.busy = true;
    current.error = "";
    try {
      await deleteLabel(label.id);
      labels = labels?.filter((l) => l.id !== label.id) ?? null;
      if (deleting?.id === label.id) deleting = null;
      changed(`Deleted “${label.name}”.`);
      void focus("title");
    } catch (err) {
      current.error = messageOf(err, "The label couldn't be deleted.");
    } finally {
      current.busy = false;
    }
  }
</script>

{#snippet badge(name: string, colour: string)}
  <span
    class={["inline-block max-w-full truncate rounded-full px-2 align-bottom text-xs font-medium", labelBadgeClass]}
    style={labelStyle(colour)}
    title={name}>{name}</span
  >
{/snippet}

{#snippet fields(form: Form)}
  {const id = $derived(form.id ?? "new")}
  <form
    class="flex flex-col gap-3"
    aria-label={form.id === null ? "New label" : "Edit label"}
    onsubmit={(event) => {
      event.preventDefault();
      void submit(form);
    }}
    oninput={() => (form.error = "")}
  >
    <p data-preview>{@render badge(form.name.trim().toLowerCase() || "label preview", form.colour.trim())}</p>
    <div class="grid gap-3 sm:grid-cols-[minmax(0,1fr)_auto_minmax(0,2fr)]">
      <div>
        <label class="mb-1 block font-medium" for="{uid}-{id}-name">Name</label>
        <input
          id="{uid}-{id}-name"
          class={inputClass}
          maxlength="50"
          autocomplete="off"
          readonly={form.saving}
          bind:value={form.name}
          {@attach (el) => {
            if (form.id !== null) el.focus();
          }}
        />
      </div>
      <div>
        <label class="mb-1 block font-medium" for="{uid}-{id}-colour">Colour</label>
        <div class="flex gap-1">
          <!-- It only knows whole colours, so it shows black while one is being typed. -->
          <input
            type="color"
            class="h-8.5 w-10 shrink-0 rounded-md border border-control bg-canvas p-1"
            aria-label="Pick a colour"
            disabled={form.saving}
            bind:value={
              () => (COLOUR.test(form.colour.trim()) ? form.colour.trim().toLowerCase() : "#000000"),
              (value) => (form.colour = value)
            }
          />
          <input
            id="{uid}-{id}-colour"
            class={[inputClass, "font-mono"]}
            autocomplete="off"
            spellcheck="false"
            readonly={form.saving}
            bind:value={form.colour}
          />
        </div>
      </div>
      <div>
        <label class="mb-1 block font-medium" for="{uid}-{id}-description">Description (optional)</label>
        <input
          id="{uid}-{id}-description"
          class={inputClass}
          maxlength="200"
          autocomplete="off"
          readonly={form.saving}
          bind:value={form.description}
        />
      </div>
    </div>
    {#if form.error}<p class="text-fail" role="alert">{form.error}</p>{/if}
    <div class="flex gap-2">
      <button class={primaryClass} disabled={form.saving || !form.name.trim()}>
        {form.saving ? "Saving…" : form.id === null ? "Add label" : "Save label"}
      </button>
      {#if form.id !== null}
        <button type="button" class={buttonClass} disabled={form.saving} onclick={closeEdit}>Cancel</button>
      {/if}
    </div>
  </form>
{/snippet}

<section class="mb-8" aria-labelledby="{uid}-title">
  <h2 id="{uid}-title" class="mb-2 border-b border-line pb-1 text-base font-semibold" tabindex="-1">Labels</h2>
  <div class="mb-3 rounded-md border border-line bg-surface p-3">{@render fields(creating)}</div>
  <!-- Always here, so that screen readers announce it. -->
  <p class="mb-2 text-pass empty:hidden" role="status">{notice}</p>
  {#if loadError}<p class="mb-2 text-fail" role="alert">{loadError}</p>{/if}

  {#if labels?.length}
    <ul class="divide-y divide-line rounded-md border border-line" aria-label="Labels">
      {#each labels as label (label.id)}
        <li class="px-3 py-2">
          {#if editing?.id === label.id}
            {@render fields(editing)}
          {:else}
            <div class="flex flex-wrap items-center gap-x-4 gap-y-1">
              <div class="min-w-0 sm:w-48">{@render badge(label.name, label.colour)}</div>
              <p class="min-w-40 flex-1 break-words text-muted">{label.description}</p>
              <span class="text-xs text-muted">{plural(label.issue_count, "issue")}</span>
              <div class="flex gap-3">
                <button
                  id="{uid}-edit-{label.id}"
                  class={linkButtonClass}
                  aria-label={`Edit ${label.name}`}
                  onclick={() => {
                    editing = edit(label);
                    if (deleting?.id === label.id) deleting = null;
                  }}>Edit</button
                >
                <button
                  id="{uid}-delete-{label.id}"
                  class="rounded-sm text-fail hover:underline"
                  aria-label={`Delete ${label.name}`}
                  aria-expanded={deleting?.id === label.id}
                  onclick={() => (deleting = { id: label.id, error: "", busy: false })}>Delete</button
                >
              </div>
            </div>
          {/if}
          {#if deleting?.id === label.id}
            <div
              class="mt-2 flex flex-wrap items-center gap-2 rounded-md border border-fail p-2"
              role="group"
              aria-labelledby="{uid}-confirm"
            >
              <p id="{uid}-confirm" class="min-w-0 flex-1 basis-60 break-words">
                Delete “{label.name}”?
                {label.issue_count ? `It is removed from ${plural(label.issue_count, "issue")}.` : "No issues use it."}
                You can't undo this.
              </p>
              <button
                class={buttonClass}
                disabled={deleting.busy}
                onclick={() => {
                  deleting = null;
                  void focus(`delete-${label.id}`);
                }}
                {@attach (el) => el.focus()}>Cancel</button
              >
              <button class={dangerClass} disabled={deleting.busy} onclick={() => confirmDelete(label)}>
                {deleting.busy ? "Deleting…" : "Delete label"}
              </button>
              {#if deleting.error}<p class="basis-full text-fail" role="alert">{deleting.error}</p>{/if}
            </div>
          {/if}
        </li>
      {/each}
    </ul>
  {:else if labels}
    <p class="text-muted">This project has no labels.</p>
  {:else if !loadError}
    <p class="text-muted">Loading…</p>
  {/if}
</section>
