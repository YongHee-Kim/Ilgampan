import type { Attachment, MediaType } from "./types";

export interface AttachmentGroup {
  /** Stays the same when the issue is fetched again. */
  key: string;
  /** Empty for a single file. */
  set: string;
  attachments: Attachment[];
}

/** Files of one set together, at the place of its first file. A file without a set is its own group. */
export function groupAttachments(attachments: readonly Attachment[]): AttachmentGroup[] {
  const groups: AttachmentGroup[] = [];
  const sets = new Map<string, AttachmentGroup>();
  for (const a of attachments) {
    const known = a.set ? sets.get(a.set) : undefined;
    if (known) {
      known.attachments.push(a);
      continue;
    }
    const group = { key: a.set ? `set ${a.set}` : `file ${a.id}`, set: a.set, attachments: [a] };
    groups.push(group);
    if (a.set) sets.set(a.set, group);
  }
  return groups;
}

export interface CompareGroup {
  key: string;
  /** "single" is shown as it is, because there is nothing of its type to compare it with. */
  kind: "audio" | "video" | "image" | "single";
  attachments: Attachment[];
}

/** Sound can only be compared with sound, and so on, so a mixed set becomes several comparisons. */
export function compareGroups(attachments: readonly Attachment[]): CompareGroup[] {
  const byType = new Map<MediaType, Attachment[]>();
  for (const a of attachments) byType.set(a.media_type, [...(byType.get(a.media_type) ?? []), a]);
  return [...byType].flatMap(([type, files]): CompareGroup[] =>
    type === "other" || files.length === 1
      ? files.map((a) => ({ key: String(a.id), kind: "single", attachments: [a] }))
      : [{ key: files.map((a) => a.id).join(), kind: type, attachments: files }],
  );
}

/** More decoded sound than this at once could make the browser tab run out of memory. */
const DECODE_LIMIT = 768 * 1024 * 1024;
/** Decoded size compared with the file, for 48 kHz stereo: 16-bit PCM, about half that, and 128 kbit/s. */
const GROWTH: Record<string, number> = { ".wav": 2, ".flac": 4 };
const LOSSY_GROWTH = 24;

/** False if the versions are so long that they should be streamed instead, with a short pause when switching. */
export function canDecode(attachments: readonly Pick<Attachment, "ext" | "size_bytes">[]): boolean {
  const bytes = attachments.reduce((sum, a) => sum + a.size_bytes * (GROWTH[a.ext] ?? LOSSY_GROWTH), 0);
  return bytes <= DECODE_LIMIT;
}

/** "9.6 MB" */
export function formatSize(bytes: number): string {
  if (bytes < 1000) return `${bytes} B`;
  if (bytes < 999_500) return `${Math.round(bytes / 1000)} kB`;
  return `${(bytes / 1_000_000).toFixed(1)} MB`;
}
