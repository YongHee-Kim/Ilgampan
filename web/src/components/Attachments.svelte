<script lang="ts">
  // The files of one comment: sets to compare, and single files.
  import { groupAttachments } from "../lib/playback-groups";
  import type { Attachment } from "../lib/types";
  import CompareViewer from "./CompareViewer.svelte";
  import MediaPreview from "./MediaPreview.svelte";

  interface Props {
    /** Of one comment, or of the issue body. */
    attachments: Attachment[];
    /** Shows only these sets, for example beside a checklist item. */
    sets?: readonly string[];
    /** Leaves these sets out, because they are shown elsewhere. */
    withoutSets?: readonly string[];
  }
  let { attachments, sets, withoutSets = [] }: Props = $props();

  const groups = $derived(
    groupAttachments(attachments).filter(
      (g) => (!sets || (g.set !== "" && sets.includes(g.set))) && !(g.set && withoutSets.includes(g.set)),
    ),
  );
</script>

{#if groups.length}
  <div class="flex flex-col gap-3">
    {#each groups as group (group.key)}
      {#if group.set}
        <CompareViewer name={group.set} versions={group.attachments} />
      {:else}
        <MediaPreview attachment={group.attachments[0]} />
      {/if}
    {/each}
  </div>
{/if}
