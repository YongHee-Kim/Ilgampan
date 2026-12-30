<script lang="ts">
  import { issueHref } from "../lib/router.svelte";
  import type { IssueRef } from "../lib/types";
  import IssueListBadge from "./IssueListBadge.svelte";

  interface Props {
    refs: readonly IssueRef[];
  }
  let { refs }: Props = $props();
</script>

{#if refs.length}
  <section class="min-w-0" aria-label="Mentioned in">
    <h2 class="mb-1.5 text-xs font-semibold tracking-wide text-muted uppercase">Mentioned in</h2>
    <ul class="space-y-1.5">
      {#each refs as ref (ref.id)}
        <li class="flex items-start gap-2 text-sm">
          <span class="mt-0.5 shrink-0"><IssueListBadge status={ref.status} /></span>
          <a class="min-w-0 break-words text-ink hover:text-accent hover:underline" href={issueHref(ref.project_slug, ref.number)}>
            <span class="font-mono text-xs text-muted">#{ref.number}</span>
            <span> {ref.title}</span>
          </a>
        </li>
      {/each}
    </ul>
  </section>
{/if}
