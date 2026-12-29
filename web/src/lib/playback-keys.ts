// Which keys control the active player, and when they belong to something else on the page.

export type KeyAction = { type: "toggle" } | { type: "choose"; index: number } | { type: "timestamp" };

/** Inputs that take no text, so letters and digits pressed there are free to use. */
const NOT_TEXT = ["button", "checkbox", "color", "file", "image", "radio", "range", "reset", "submit"];
const TYPING = [
  `input${NOT_TEXT.map((type) => `:not([type="${type}"])`).join("")}`,
  "textarea",
  "select",
  "[contenteditable]:not([contenteditable='false'])",
  "[role='textbox']",
].join(", ");
/** Space already does something here. */
const TAKES_SPACE = [
  "button",
  "summary",
  "audio",
  "video",
  "[role='button']",
  `input:not([type="range"])`,
].join(", ");
const DIALOG = "dialog[open], [role='dialog'], [aria-modal='true']";

/** Null if the key isn't for the player. */
export function keyAction(event: KeyboardEvent): KeyAction | null {
  if (event.defaultPrevented || event.isComposing) return null;
  if (event.ctrlKey || event.altKey || event.metaKey || event.shiftKey) return null;
  // Also catches a dialog that is open while the page behind it has the focus.
  if (document.querySelector(DIALOG)) return null;
  const target = event.target instanceof Element ? event.target : null;
  if (target?.closest(TYPING)) return null;

  if (event.key === " ") return target?.closest(TAKES_SPACE) ? null : { type: "toggle" };
  if (/^[1-9]$/.test(event.key)) return { type: "choose", index: Number(event.key) - 1 };
  if (isT(event)) return { type: "timestamp" };
  return null;
}

/** With a Korean or similar keyboard switched on, `key` isn't a Latin letter, so go by the key's place. */
function isT({ key, code }: KeyboardEvent): boolean {
  return /^[a-z]$/i.test(key) ? key.toLowerCase() === "t" : code === "KeyT";
}
