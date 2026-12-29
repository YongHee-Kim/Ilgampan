<script lang="ts">
  import { fullTime, shortTime } from "./IssueListShared";

  interface Props {
    iso: string;
  }
  let { iso }: Props = $props();
</script>

<time class="whitespace-nowrap" datetime={iso} title={fullTime(iso)}>{shortTime(iso)}</time>
