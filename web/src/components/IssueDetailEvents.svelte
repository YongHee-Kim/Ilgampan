<script lang="ts">
  // Changes of an issue that came one after the other, without a comment between them.
  import { ASSIGNEE_TEXT } from "../lib/labels";
  import type { Assignee, IssueEvent, Status } from "../lib/types";
  import { authorName, linkButtonClass, STATUS_TEXT } from "./IssueListShared";
  import IssueDetailEdit from "./IssueDetailEdit.svelte";
  import IssueListTime from "./IssueListTime.svelte";

  interface Props {
    events: readonly IssueEvent[];
    /** The description after each edit of it, by event id. */
    edited: ReadonlyMap<number, string>;
  }
  let { events, edited }: Props = $props();

  /** Edits whose changes are shown, by event id. */
  let opened = $state<Record<number, boolean>>({});

  const statusText = (value: string) => STATUS_TEXT[value as Status] ?? value;
  const assigneeText = (value: string) => ASSIGNEE_TEXT[value as Assignee] ?? value;
</script>

{#snippet strong(text: string)}<span class="font-medium break-words text-ink">{text}</span>{/snippet}

<ul class="flex flex-col gap-1 border-l-2 border-line pl-3 text-xs text-muted" aria-label="Changes">
  {#each events as event (event.id)}
    <li>
      {@render strong(authorName(event))}
      {#if event.kind === "status" && event.old === event.new}
        started work on this
      {:else if event.kind === "status"}
        changed the status from {@render strong(statusText(event.old))} to {@render strong(statusText(event.new))}
      {:else if event.kind === "title"}
        changed the title from <del class="break-words">{event.old}</del> to {@render strong(event.new)}
      {:else if event.kind === "body"}
        edited the description
      {:else if event.kind === "repo_ref"}
        {#if !event.new}
          cleared the branch/ref {@render strong(event.old)}
        {:else if !event.old}
          set the branch/ref to {@render strong(event.new)}
        {:else}
          changed the branch/ref from {@render strong(event.old)} to {@render strong(event.new)}
        {/if}
      {:else if event.kind === "label_added"}
        added the label {@render strong(event.new)}
      {:else if event.kind === "label_removed"}
        removed the label {@render strong(event.old)}
      {:else if !event.new}
        removed the assignee {@render strong(assigneeText(event.old))}
      {:else if !event.old}
        assigned this to {@render strong(assigneeText(event.new))}
      {:else}
        changed the assignee from {@render strong(assigneeText(event.old))} to {@render strong(assigneeText(event.new))}
      {/if}
      <span aria-hidden="true">·</span>
      <IssueListTime iso={event.created_at} />
      {#if event.kind === "body"}
        <span aria-hidden="true">·</span>
        <button
          type="button"
          class={linkButtonClass}
          aria-expanded={!!opened[event.id]}
          onclick={() => (opened[event.id] = !opened[event.id])}
        >
          {opened[event.id] ? "Hide changes" : "Show changes"}
        </button>
        {#if opened[event.id]}<IssueDetailEdit before={event.old} after={edited.get(event.id) ?? ""} />{/if}
      {/if}
    </li>
  {/each}
</ul>
