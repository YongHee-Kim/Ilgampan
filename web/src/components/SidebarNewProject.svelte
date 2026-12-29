<script lang="ts">
  import { ApiError, createProject } from "../lib/api";
  import type { Project } from "../lib/types";
  import { buttonClass, inputClass, primaryClass } from "./IssueListShared";

  interface Props {
    onCreated: (project: Project) => void;
    onCancel: () => void;
  }
  let { onCreated, onCancel }: Props = $props();

  const uid = $props.id();
  let name = $state("");
  let typedSlug = $state<string | null>(null); // null = follow the name
  let repoTag = $state("");
  let slugError = $state("");
  let error = $state("");
  let saving = $state(false);

  const slug = $derived(typedSlug ?? suggest(name));
  const ready = $derived(name.trim() !== "" && slug !== "" && !saving);

  function suggest(text: string): string {
    return text
      .normalize("NFKD")
      .replace(/\p{M}/gu, "")
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .slice(0, 40)
      .replace(/^-|-$/g, "");
  }

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    if (!ready) return;
    error = slugError = "";
    if (!/^[a-z0-9-]{1,40}$/.test(slug)) {
      slugError = "Use 1 to 40 characters: a-z, 0-9 and -.";
      return;
    }
    saving = true;
    try {
      onCreated(await createProject({ slug, name: name.trim(), repo_tag: repoTag.trim() }));
    } catch (err) {
      const message = err instanceof ApiError ? err.message : "The project couldn't be created.";
      if (err instanceof ApiError && err.status === 409) slugError = message;
      else error = message;
    } finally {
      saving = false;
    }
  }
</script>

<form class="flex flex-col gap-2 rounded-md border border-line bg-canvas p-2" aria-label="New project" onsubmit={submit}>
  <div>
    <label class="mb-0.5 block text-xs font-medium" for="{uid}-name">Name</label>
    <input id="{uid}-name" class={inputClass} bind:value={name} {@attach (el) => el.focus()} />
  </div>
  <div>
    <label class="mb-0.5 block text-xs font-medium" for="{uid}-slug">Slug (used by agents)</label>
    <input
      id="{uid}-slug"
      class={[inputClass, "font-mono", slugError && "border-fail"]}
      bind:value={
        () => slug,
        (value) => {
          typedSlug = value;
          slugError = "";
        }
      }
      maxlength="40"
      aria-invalid={slugError ? "true" : undefined}
      aria-describedby={slugError ? `${uid}-slug-error` : undefined}
    />
    {#if slugError}<p id="{uid}-slug-error" class="mt-0.5 text-xs text-fail" role="alert">{slugError}</p>{/if}
  </div>
  <div>
    <label class="mb-0.5 block text-xs font-medium" for="{uid}-tag">Repository (optional)</label>
    <input id="{uid}-tag" class={[inputClass, "font-mono"]} bind:value={repoTag} />
  </div>
  {#if error}<p class="text-xs text-fail" role="alert">{error}</p>{/if}
  <div class="flex justify-end gap-2">
    <button type="button" class={buttonClass} onclick={onCancel}>Cancel</button>
    <button class={primaryClass} disabled={!ready}>{saving ? "Creating…" : "Create"}</button>
  </div>
</form>
