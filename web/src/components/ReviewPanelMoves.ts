// Turns an answer that can't be posted any more into plain text for another box.
import type { DraftContent } from "../lib/drafts.svelte";
import type { ChecklistItem, Verdict } from "../lib/types";

export const CHOICES: Record<Exclude<Verdict, "">, string> = {
  green: "Approve",
  amber: "Approve with follow-ups",
  red: "Request changes",
};

/**
 * Marks and the verdict belong to one review, so another review gets only the words.
 * A comment can still tell the agent about them.
 */
export function answerAsText(
  { text, verdict, answers }: DraftContent,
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
  if (withMarks && verdict) parts.push(`Review ${reviewNumber}, verdict not posted: ${CHOICES[verdict]}`);
  return parts.join("\n\n");
}
