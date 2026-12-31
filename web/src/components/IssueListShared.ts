// Wording, times and button styles shared by the sidebar, the issue list and the issue page.
import { createSubscriber } from "svelte/reactivity";
import type { Status, Verdict } from "../lib/types";

export const STATUSES: readonly Status[] = ["open", "in_progress", "blocked", "review", "closed"];

export const STATUS_TEXT: Record<Status, string> = {
  open: "Open",
  in_progress: "In progress",
  blocked: "Blocked",
  review: "In review",
  closed: "Closed",
};

export const VERDICT_TEXT: Record<Exclude<Verdict, "">, string> = {
  green: "Approved",
  amber: "Approved with follow-ups",
  red: "Changes requested",
};

export const authorName = (item: { author: string; agent_name: string }) =>
  item.author === "human" ? "You" : item.agent_name || "Agent";

/** "1 issue", "2 issues". */
export const plural = (count: number, word: string) => `${count} ${word}${count === 1 ? "" : "s"}`;

/** "Audio, dsp ,," becomes ["Audio", "dsp"]. The server does the rest. */
export const splitLabels = (text: string) =>
  text
    .split(",")
    .map((label) => label.trim())
    .filter(Boolean);

export const buttonClass = "rounded-md border border-control px-3 py-1.5 font-medium hover:bg-hover disabled:opacity-50";
export const primaryClass = "rounded-md bg-accent px-3 py-1.5 font-medium text-on-solid disabled:opacity-50";
export const dangerClass = "rounded-md bg-fail px-3 py-1.5 font-medium text-on-solid disabled:opacity-50";
export const linkButtonClass = "rounded-sm text-accent hover:underline disabled:opacity-50";
export const inputClass = "w-full rounded-md border border-control bg-canvas px-2 py-1.5";

const everyHalfMinute = createSubscriber((update) => {
  const timer = setInterval(update, 30_000);
  return () => clearInterval(timer);
});

/** "5 min ago", or a date after a week. Stays current when used in markup. */
export function shortTime(iso: string): string {
  everyHalfMinute();
  const minutes = Math.floor((Date.now() - Date.parse(iso)) / 60_000);
  if (minutes < 1) return "just now";
  if (minutes < 60) return `${minutes} min ago`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours} h ago`;
  const days = Math.floor(hours / 24);
  if (days < 7) return days === 1 ? "1 day ago" : `${days} days ago`;
  return new Date(iso).toLocaleDateString("en-GB");
}

/** "Tuesday 29 December 2026 at 21:30:00", in local time. */
export const fullTime = (iso: string) =>
  new Date(iso).toLocaleString("en-GB", { dateStyle: "full", timeStyle: "medium" });
