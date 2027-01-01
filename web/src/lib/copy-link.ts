import { showToast } from "./toast.svelte";

/** Copies the full address of a place on the board, such as "#/issues/piano/42". `what` names it if that fails. */
export async function copyLink(href: string, what: "issue" | "comment"): Promise<void> {
  try {
    await navigator.clipboard.writeText(`${location.origin}${location.pathname}${href}`);
    showToast("Link copied.");
  } catch {
    showToast(`Could not copy. Open the ${what}'s link here, and copy it from the address bar.`, { tone: "error", href });
  }
}
