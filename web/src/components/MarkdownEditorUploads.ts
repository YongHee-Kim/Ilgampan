// Uploads for a text editor. They belong to the draft and not to the page, so they go on when the user leaves it.
import { ApiError } from "../lib/api";
import type { Draft, Upload } from "../lib/drafts.svelte";
import type { Attachment } from "../lib/types";

export interface UploadTarget {
  /** Stores one file. It rejects with an ApiError whose message the user can read. */
  send: (file: File, signal: AbortSignal) => Promise<Attachment>;
  /** What stands for the file in the Markdown. Its `url` if left out. */
  address?: (file: Attachment) => string;
}

let nextKey = 1;

/** As in docs/api-contract.md. The page can't show any other type inside a text. */
export const isPicture = (file: File) => /\.(?:png|jpe?g|gif|webp|avif)$/i.test(file.name);

export const addressOf = (target: UploadTarget | undefined, file: Attachment) => target?.address?.(file) ?? file.url;

/** A file name as Markdown that shows just the name. */
export const plain = (name: string) => name.replace(/[\\[\]`*_~<&#]/g, "\\$&");
/** The same in a picture's description, where fewer characters matter. */
const alt = (name: string) => name.replace(/[\\[\]`]/g, "\\$&");

/** Starts an upload. If it goes into the text, the caller puts `placeholder` there. */
export function startUpload(draft: Draft, target: UploadTarget, file: File, inText: boolean): Upload {
  const key = nextKey++;
  const placeholder = inText ? `![Uploading ${alt(file.name)}…](uploading-${key})` : "";
  const entry: Upload = { key, file, placeholder, error: "", canRetry: true, abort: new AbortController() };
  draft.uploads = [...draft.uploads, entry];
  void run(draft, target, entry);
  return entry;
}

async function run(draft: Draft, target: UploadTarget, entry: Upload) {
  const { key, file, placeholder, abort } = entry;
  try {
    const stored = await target.send(file, abort.signal);
    if (abort.signal.aborted) return;
    const picture = stored.media_type === "image" ? `![${alt(stored.filename)}](${addressOf(target, stored)})` : "";
    draft.finish(placeholder, picture);
    draft.addFile(stored);
    draft.uploads = draft.uploads.filter((u) => u.key !== key);
  } catch (err) {
    if (abort.signal.aborted) return;
    const known = err instanceof ApiError;
    const error = known ? err.message : "The upload failed.";
    const canRetry = !(known && err.status === 413); // The same file would be too large again.
    draft.finish(placeholder, "");
    draft.uploads = draft.uploads.map((u) => (u.key === key ? { ...u, error, canRetry } : u));
  }
}

export function cancelUpload(draft: Draft, entry: Upload) {
  entry.abort.abort();
  draft.finish(entry.placeholder, "");
  draft.uploads = draft.uploads.filter((u) => u.key !== entry.key);
}
