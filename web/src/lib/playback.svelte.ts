// Connects whatever plays on the page with the text fields that take timestamps, so that neither knows the other.
// It also keeps to one player at a time, and handles the keys for the active one.
import { keyAction, type KeyAction } from "./playback-keys";
import { formatTimestamp, type TimestampRef } from "./timestamps";
import { showToast } from "./toast.svelte";

/** One player on the page. With several versions, it has several attachments and one position. */
export interface PlaybackSource {
  readonly attachmentIds: readonly number[];
  /** What is heard now, or was heard last. */
  position(): { attachmentId: number; seconds: number };
  playFrom(ref: TimestampRef): void;
  pause(): void;

  // For the keyboard and for scrolling. Every player in playback-player.ts has these.
  readonly playing?: boolean;
  /** Scrolled into view by playFrom. */
  readonly element?: HTMLElement | null;
  toggle?(): void;
  /** Chooses a version, counted from 0. It ignores numbers that it doesn't have. */
  choose?(index: number): void;
}

type InsertText = (text: string) => void;

class Playback {
  /** The source that played last. */
  active = $state.raw<PlaybackSource | null>(null);
  private sources = new Set<PlaybackSource>();
  private fields: InsertText[] = [];

  /** Returns the function that removes it again. */
  register(source: PlaybackSource): () => void {
    if (!this.sources.size) document.addEventListener("keydown", this.onKeyDown);
    this.sources.add(source);
    return () => {
      this.sources.delete(source);
      if (this.active === source) this.active = null;
      if (!this.sources.size) document.removeEventListener("keydown", this.onKeyDown);
    };
  }

  /** Call when a source starts to play. Only one plays at a time. */
  started(source: PlaybackSource) {
    for (const other of this.sources) if (other !== source) other.pause();
    this.active = source;
  }

  /** Call when the user moves a source that may be paused. The keys then go to it, unless another one plays. */
  used(source: PlaybackSource) {
    if (!this.active?.playing) this.active = source;
  }

  /** False if nothing on the page can play it. */
  playFrom(ref: TimestampRef): boolean {
    const able = [...this.sources].filter((s) => s.attachmentIds.includes(ref.attachmentId));
    // The same set may be shown twice, so stay with the one in use.
    const source = able.find((s) => s === this.active) ?? able[0];
    if (!source) return false;
    if (source.element) reveal(source.element);
    // After a mouse click on a timestamp, Space should pause, and not press the timestamp again.
    const pressed = document.activeElement;
    if (pressed instanceof HTMLButtonElement && !pressed.matches(":focus-visible")) pressed.blur();
    source.playFrom(ref);
    return true;
  }

  /** Registers a text field. Returns `use`, to call when it gets the focus, and `remove`. */
  registerField(insert: InsertText): { use: () => void; remove: () => void } {
    const remove = () => {
      this.fields = this.fields.filter((f) => f !== insert);
    };
    this.fields.unshift(insert);
    return {
      use: () => {
        remove();
        this.fields.push(insert);
      },
      remove,
    };
  }

  /**
   * Puts the current position into the field used last. False if there is no position or no field.
   * It takes the active source, unless another one is given.
   */
  insertTimestamp(source: PlaybackSource | null = this.active): boolean {
    const insert = this.fields.at(-1);
    if (!source || !insert) return false;
    const { attachmentId, seconds } = source.position();
    insert(formatTimestamp(attachmentId, seconds));
    return true;
  }

  /** For the timestamp button and key: as insertTimestamp, but tells the user if there is nowhere to put it. */
  addTimestamp(source: PlaybackSource | null = this.active) {
    if (source && !this.insertTimestamp(source)) showToast("There is no comment box to add the timestamp to.");
  }

  private onKeyDown = (event: KeyboardEvent) => {
    const action = this.active && keyAction(event);
    if (!action) return;
    event.preventDefault(); // Space would scroll the page
    if (!event.repeat) this.run(action);
  };

  private run(action: KeyAction) {
    if (action.type === "toggle") this.active?.toggle?.();
    else if (action.type === "choose") this.active?.choose?.(action.index);
    else this.addTimestamp();
  }
}

function reveal(element: HTMLElement) {
  for (let e: Element | null = element; e; e = e.parentElement) {
    if (e instanceof HTMLDetailsElement) e.open = true;
  }
  const calm = window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
  // Room for the name of the set above it, and for a bar that stays at the top of the page.
  element.style.scrollMarginBlock = "6rem";
  // jsdom has no scrollIntoView.
  element.scrollIntoView?.({ block: "nearest", behavior: calm ? "auto" : "smooth" });
}

export const playback = new Playback();
