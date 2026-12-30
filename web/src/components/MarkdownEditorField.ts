// Changes a text field in such a way that the browser's own undo still works. Setting its value would clear that.
import type { Edit } from "./MarkdownEditorEdits";

let away = false;
/** True while the focus only visits a field for a moment. Focus handlers should then do nothing. */
export const isVisit = () => away;

/** False if nothing changed, for example because an open dialog keeps the focus. */
export function applyEdit(field: HTMLTextAreaElement, { from, to, insert, start, end }: Edit): boolean {
  field.focus({ preventScroll: true });
  if (document.activeElement !== field) return false;
  const before = field.value;
  field.setSelectionRange(from, to);
  // Deprecated, but no other way reaches the undo history. It sends an input event, as typing does.
  const command = insert ? "insertText" : "delete";
  if ((insert || from < to) && !document.execCommand?.(command, false, insert) && field.value === before) {
    field.setRangeText(insert, from, to, "end");
    field.dispatchEvent(new Event("input", { bubbles: true }));
  }
  field.setSelectionRange(start, end);
  return field.value !== before;
}

/** As applyEdit, but the focus and the scroll positions stay as they are. */
export function applyQuietly(field: HTMLTextAreaElement, edit: Edit): boolean {
  const active = document.activeElement;
  const { scrollX, scrollY } = window;
  const { scrollTop } = field;
  away = active !== field;
  try {
    return applyEdit(field, edit);
  } finally {
    if (away) {
      if (active instanceof HTMLElement && active !== document.body) active.focus({ preventScroll: true });
      else field.blur();
    }
    away = false;
    field.scrollTop = scrollTop;
    if (window.scrollX !== scrollX || window.scrollY !== scrollY) window.scrollTo(scrollX, scrollY);
  }
}

/** Puts text at the cursor, with spaces around it. */
export function insertAtCursor(field: HTMLTextAreaElement, inserted: string) {
  const at = field.selectionEnd;
  const before = /\S$/.test(field.value.slice(0, at)) ? " " : "";
  const after = /^\s/.test(field.value.slice(at)) ? "" : " ";
  const insert = before + inserted + after;
  applyQuietly(field, { from: at, to: at, insert, start: at + insert.length, end: at + insert.length });
}
