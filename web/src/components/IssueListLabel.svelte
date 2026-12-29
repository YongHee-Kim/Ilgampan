<script lang="ts">
  import { issuesHref } from "../lib/router.svelte";
  import type { IssueFilter } from "../lib/types";

  interface Props {
    label: string;
    /** Kept when the label is clicked. */
    filter?: IssueFilter;
  }
  let { label, filter = {} }: Props = $props();
</script>

<a
  class="inline-block max-w-full truncate rounded-full border border-line bg-surface px-2 text-xs text-muted hover:border-accent hover:text-accent"
  href={issuesHref({ ...filter, label })}
  title={`Show issues labelled ${label}`}>{label}</a
>
