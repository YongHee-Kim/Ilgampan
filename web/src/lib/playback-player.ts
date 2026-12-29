// What every player on the page has in common, whether it is one file or several versions of it.
import type { PlaybackSource } from "./playback.svelte";

export type VersionState =
  /** Not known to have a problem. It may not be loaded yet. */
  | "ok"
  /** The download failed. Choosing the version tries again. */
  | "missing"
  /** The browser can't play this format. */
  | "unplayable";

export interface PlayerVersion {
  readonly attachmentId: number;
  readonly label: string;
  readonly state: VersionState;
  /** Seconds, or 0 while unknown. */
  readonly duration: number;
}

/** What CompareViewerControls draws. All versions share one position. */
export interface Player extends PlaybackSource {
  readonly versions: readonly PlayerVersion[];
  /** Index of the version heard. */
  readonly current: number;
  /** True as soon as the user asks for it, even if it is still loading. */
  readonly playing: boolean;
  readonly loading: boolean;
  /** Of the longest version, or 0 while unknown. */
  readonly duration: number;
  /** What is heard now, in seconds. */
  readonly time: number;
  /** A problem that isn't about one version. */
  readonly error: string;
  toggle(): void;
  choose(index: number): void;
  seek(seconds: number): void;
  /** Calls back after any change except the passing of time. Returns the function that stops it. */
  subscribe(onchange: () => void): () => void;
  /** Stops the sound and frees everything. */
  destroy(): void;
}

/** What keeps to one player at a time. This is `playback`, except in some tests. */
export interface Coordinator {
  register(source: PlaybackSource): () => void;
  started(source: PlaybackSource): void;
  used(source: PlaybackSource): void;
}

/** Used by the players to keep track of who listens. */
export class Listeners {
  private all = new Set<() => void>();

  add = (listener: () => void): (() => void) => {
    // A copy, so that adding the same function twice counts as two.
    const entry = () => listener();
    this.all.add(entry);
    return () => this.all.delete(entry);
  };

  notify() {
    for (const listener of [...this.all]) listener();
  }

  clear() {
    this.all.clear();
  }
}

/** The end of a timestamp, if it can be used. */
export const endOf = (ref: { start: number; end: number | null }) =>
  ref.end !== null && ref.end > ref.start ? ref.end : null;
