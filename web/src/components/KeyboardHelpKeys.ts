// The page's own keys: "/" to search and "?" for help. The player's keys are in lib/playback-keys.ts.

const TYPING =
  "textarea, select, [contenteditable]:not([contenteditable='false']), [role='textbox'], " +
  "input:not([type='button'], [type='checkbox'], [type='file'], [type='radio'], [type='range'], [type='submit'])";

/** True if the key was pressed for the page, and not while typing, in a dialog or as part of another shortcut. */
export function isPageKey(event: KeyboardEvent, key: "/" | "?"): boolean {
  // Shift is allowed, because many keyboards need it for these keys.
  if (event.key !== key || event.defaultPrevented || event.isComposing) return false;
  if (event.ctrlKey || event.altKey || event.metaKey) return false;
  if (document.querySelector("dialog[open]")) return false;
  return !(event.target instanceof Element && event.target.closest(TYPING));
}
