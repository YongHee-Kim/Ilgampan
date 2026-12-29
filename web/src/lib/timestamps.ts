// Timestamps in comments, such as [108@0:05.2] or [109@0:12.4-0:15]. The format is in docs/api-contract.md.

export interface TimestampRef {
  attachmentId: number;
  start: number; // Seconds
  end: number | null;
}

/** "[108@0:05.2]", exact to 0.01 s. */
export function formatTimestamp(attachmentId: number, seconds: number): string {
  return `[${attachmentId}@${formatClock(seconds)}]`;
}

/** "0:05.2", without zeros at the end. */
export function formatClock(seconds: number): string {
  const hundredths = Math.max(0, Math.round(seconds * 100));
  const minutes = Math.floor(hundredths / 6000);
  const [whole, decimals] = ((hundredths % 6000) / 100).toFixed(2).split(".");
  const fraction = decimals.replace(/0+$/, "");
  return `${minutes}:${whole.padStart(2, "0")}${fraction && `.${fraction}`}`;
}

export interface TimestampMatch {
  index: number;
  /** As written, with the brackets. */
  text: string;
  /** The time as written, such as "0:12.4-0:15". */
  clock: string;
  ref: TimestampRef;
}

const PATTERN = /\[(\d+)@(\d+):([0-5]\d(?:\.\d{1,3})?)(?:-(\d+):([0-5]\d(?:\.\d{1,3})?))?\]/g;

/** Finds the timestamps in plain text. Leaves out those that end before they start. */
export function findTimestamps(text: string): TimestampMatch[] {
  const found: TimestampMatch[] = [];
  for (const match of text.matchAll(PATTERN)) {
    const [whole, id, minutes, seconds, endMinutes, endSeconds] = match;
    const attachmentId = Number(id);
    const start = toSeconds(minutes, seconds);
    const end = endMinutes === undefined ? null : toSeconds(endMinutes, endSeconds);
    if (!Number.isSafeInteger(attachmentId) || !Number.isFinite(start)) continue;
    if (end !== null && !(Number.isFinite(end) && end > start)) continue;
    found.push({
      index: match.index,
      text: whole,
      clock: whole.slice(whole.indexOf("@") + 1, -1),
      ref: { attachmentId, start, end },
    });
  }
  return found;
}

/** Rounded to the millisecond, because 60 + 5.2 is not exactly 65.2. */
const toSeconds = (minutes: string, seconds: string) =>
  Math.round((Number(minutes) * 60 + Number(seconds)) * 1000) / 1000;
