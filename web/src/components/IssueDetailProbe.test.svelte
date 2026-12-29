<script lang="ts">
  // Stands in for Attachments in a test, and reports each list that it receives.
  import type { Attachment } from "../lib/types";

  interface Props {
    attachments: Attachment[];
  }
  let { attachments }: Props = $props();
  const record = (globalThis as unknown as { recordAttachments: (list: Attachment[]) => void }).recordAttachments;
  $effect(() => record(attachments));
</script>

<p data-testid="attachments">{attachments.length}</p>
