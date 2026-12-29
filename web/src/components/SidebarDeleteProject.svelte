<script lang="ts">
  import { ApiError, deleteProject } from "../lib/api";
  import type { Project } from "../lib/types";
  import { buttonClass } from "./IssueListShared";

  interface Props {
    project: Project;
    onDeleted: () => void;
    onCancel: () => void;
  }
  let { project, onDeleted, onCancel }: Props = $props();

  const uid = $props.id();
  let error = $state("");
  let deleting = $state(false);
  const total = $derived(Object.values(project.counts).reduce((sum, n) => sum + n, 0));

  async function confirm() {
    deleting = true;
    error = "";
    try {
      await deleteProject(project.id);
      onDeleted();
    } catch (err) {
      error = err instanceof ApiError ? err.message : "The project couldn't be deleted.";
      deleting = false;
    }
  }
</script>

<dialog
  class="m-auto w-96 max-w-[calc(100vw-2rem)] rounded-md border border-line bg-canvas p-4 text-ink shadow-lg backdrop:bg-black/50"
  aria-labelledby="{uid}-title"
  aria-describedby="{uid}-text"
  onclose={onCancel}
  {@attach (el) => el.showModal()}
>
  <h2 id="{uid}-title" class="mb-2 text-base font-semibold break-words">Delete {project.name}?</h2>
  <p id="{uid}-text" class="mb-4">
    {#if total}
      This deletes its {total === 1 ? "1 issue" : `${total} issues`}, closed ones included, with all their comments,
      reviews and files.
    {:else}
      The project has no issues.
    {/if}
    You can't undo this.
  </p>
  {#if error}<p class="mb-3 text-fail" role="alert">{error}</p>{/if}
  <div class="flex justify-end gap-2">
    <button class={buttonClass} onclick={onCancel}>Cancel</button>
    <button
      class="rounded-md bg-fail px-3 py-1.5 font-medium text-on-solid disabled:opacity-50"
      disabled={deleting}
      onclick={confirm}>{deleting ? "Deleting…" : "Delete project"}</button
    >
  </div>
</dialog>
