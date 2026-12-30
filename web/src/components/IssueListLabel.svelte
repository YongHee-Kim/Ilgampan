<script lang="ts">
  import { labelBadgeClass, labelStyle } from "../lib/labels";
  import { issuesHref } from "../lib/router.svelte";
  import type { IssueLabel, IssueListQuery } from "../lib/types";

  interface Props {
    label: IssueLabel;
    /** Kept when the label is clicked. */
    filter?: IssueListQuery;
    /** False where a click means something else, or nothing. */
    link?: boolean;
  }
  let { label, filter = {}, link = true }: Props = $props();

  const badge = ["inline-block max-w-full truncate rounded-full px-2 align-bottom text-xs font-medium", labelBadgeClass];
</script>

{#if link}
  <a
    class={[badge, "hover:underline"]}
    style={labelStyle(label.colour)}
    href={issuesHref({ ...filter, label: label.name })}
    title={label.description || `Show issues labelled ${label.name}`}>{label.name}</a
  >
{:else}
  <span class={badge} style={labelStyle(label.colour)} title={label.description || `Label: ${label.name}`}>{label.name}</span>
{/if}
