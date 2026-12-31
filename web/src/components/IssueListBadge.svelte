<script lang="ts">
  import type { Status, Verdict } from "../lib/types";
  import { STATUS_TEXT, VERDICT_TEXT } from "./IssueListShared";

  type Props = { status: Status } | { verdict: Exclude<Verdict, ""> };
  let props: Props = $props();

  const STATUS_CLASS: Record<Status, string> = {
    open: "bg-status-open-soft text-status-open",
    in_progress: "bg-status-in-progress-soft text-status-in-progress",
    blocked: "bg-status-blocked-soft text-status-blocked",
    review: "bg-status-review-soft text-status-review",
    closed: "bg-status-closed-soft text-status-closed",
  };
  const VERDICT_CLASS = {
    green: "border border-verdict-green text-verdict-green",
    amber: "border border-verdict-amber text-verdict-amber",
    red: "border border-verdict-red text-verdict-red",
  };
</script>

<span
  class={[
    "inline-block rounded-full px-2 py-0.5 text-xs font-medium whitespace-nowrap",
    "status" in props ? STATUS_CLASS[props.status] : VERDICT_CLASS[props.verdict],
  ]}>{"status" in props ? STATUS_TEXT[props.status] : VERDICT_TEXT[props.verdict]}</span
>
