// Turns an answer that can't be posted any more into plain text for another box.
import type { DraftContent } from "../lib/drafts.svelte";
import type { ChecklistItem } from "../lib/types";

/** Marks belong to one review, so another review gets only the notes. A comment can still tell the agent the marks. */
export function answerAsText(
  { text, answers }: DraftContent,
  checklist: readonly ChecklistItem[],
  reviewNumber: number,
  withMarks: boolean,
): string {
  const parts = text.trim() ? [`On review ${reviewNumber}: ${text.trim()}`] : [];
  for (const { id, position } of checklist) {
    const { mark = "", note = "" } = answers[id] ?? {};
    const shown = withMarks ? mark : "";
    if (!note.trim() && !shown) continue;
    const check = `Review ${reviewNumber}, check ${position}${shown && ` (${shown})`}`;
    parts.push(note.trim() ? `${check}: ${note.trim()}` : check);
  }
  return parts.join("\n\n");
}
