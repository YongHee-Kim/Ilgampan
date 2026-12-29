<script lang="ts">
  import { formatSize } from "../lib/playback-groups";
  import type { Attachment } from "../lib/types";

  interface Props {
    attachment: Attachment;
  }
  let { attachment }: Props = $props();
</script>

<a class="break-all text-accent hover:underline" href={attachment.url} download={attachment.filename}
  >Download {attachment.filename}</a
>
<span class="whitespace-nowrap text-muted">({formatSize(attachment.size_bytes)})</span>
