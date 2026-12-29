import { endOf, Listeners, type Coordinator, type Player, type PlayerVersion } from "./playback-player";
import type { TimestampRef } from "./timestamps";

/**
 * One thing that plays by itself: a media element, or a web player.
 * The `Player` in docs/web-player-contract.md fits this as it is.
 */
export interface Playable {
  play(): Promise<void>;
  pause(): void;
  /** May resolve once the new position is ready to be shown. */
  seek(seconds: number): void | Promise<void>;
  /** What is heard now, in seconds. */
  readonly currentTime: number;
  readonly duration: number;
  readonly paused: boolean;
  /** Play, pause, seek or end, whoever caused it. */
  onchange: (() => void) | null;
  /** True if it turned out that it can't be played. */
  readonly failed?: boolean;
  /** Called before the first use of the set, to load more than the length. */
  prepare?(): void;
  destroy(): void;
}

export interface MediaVersion {
  attachmentId: number;
  label: string;
  media: Playable;
}

const END_SLACK = 0.01;
const END_CHECK_MS = 50;

/**
 * Plays one version at a time, with one position for all. Changing version may take a moment.
 * Used for video, for single files, and for web players.
 *
 * It also follows a player that the user controls directly, such as an <audio> element with its own buttons.
 * Playback stops at the end of the version heard, even if another one is longer.
 */
export class MediaSet implements Player {
  readonly attachmentIds: readonly number[];
  readonly error = "";
  current = 0;
  /** Index of the version to show. It follows `current` once that has reached the right picture. */
  shown = 0;
  element: HTMLElement | null = null;

  private items: readonly MediaVersion[];
  private listeners = new Listeners();
  private coordinator: Coordinator;
  private unregister: () => void;
  private prepared = false;
  /** Set while a version moves to its position, and says whether to play then. */
  private moving: { play: boolean } | null = null;
  /** The shared position, while the current version isn't there: it is still moving, or it is too short. */
  private kept: number | null = null;
  private range: { start: number; end: number } | null = null;
  private wasPlaying = false;
  private ticket = 0;
  private timer: ReturnType<typeof setTimeout> | undefined;

  constructor(versions: readonly MediaVersion[], coordinator: Coordinator) {
    this.items = versions;
    this.coordinator = coordinator;
    this.attachmentIds = versions.map((v) => v.attachmentId);
    versions.forEach(({ media }, i) => (media.onchange = () => this.changed(i)));
    this.unregister = coordinator.register(this);
  }

  subscribe = this.listeners.add;

  get versions(): PlayerVersion[] {
    return this.items.map(({ attachmentId, label, media }) => ({
      attachmentId,
      label,
      state: media.failed ? "unplayable" : "ok",
      duration: lengthOf(media),
    }));
  }

  get playing(): boolean {
    return this.moving ? this.moving.play : !this.media.paused;
  }

  get loading(): boolean {
    return this.moving !== null;
  }

  get duration(): number {
    return Math.max(...this.items.map((i) => lengthOf(i.media)));
  }

  get time(): number {
    return this.kept ?? this.media.currentTime;
  }

  position() {
    const length = lengthOf(this.media);
    return {
      attachmentId: this.items[this.current].attachmentId,
      seconds: length ? Math.min(this.time, length) : this.time,
    };
  }

  toggle() {
    if (this.playing) this.pause();
    else this.play();
  }

  play() {
    if (this.playing) return;
    this.range = null;
    const length = lengthOf(this.media);
    const atEnd = length > 0 && this.time >= length - END_SLACK;
    void this.go(this.current, atEnd ? 0 : this.time, true);
  }

  pause() {
    this.range = null;
    if (this.moving) this.moving.play = false;
    this.media.pause();
    this.listeners.notify();
  }

  seek(seconds: number) {
    this.range = null;
    const longest = this.duration;
    void this.go(this.current, Math.max(0, longest ? Math.min(seconds, longest) : seconds), this.playing);
    this.coordinator.used(this);
  }

  /** Also starts to play, as for sound. */
  choose(index: number) {
    if (!this.items[index] || this.items[index].media.failed) return;
    if (index === this.current) this.play();
    else void this.go(index, this.time, true);
  }

  playFrom(ref: TimestampRef) {
    const index = this.attachmentIds.indexOf(ref.attachmentId);
    if (index === -1) return;
    const end = endOf(ref);
    this.range = end === null ? null : { start: ref.start, end };
    void this.go(index, ref.start, true);
  }

  destroy() {
    this.ticket++;
    clearTimeout(this.timer);
    this.listeners.clear();
    for (const { media } of this.items) {
      media.onchange = null;
      media.destroy();
    }
    this.unregister();
  }

  private get media(): Playable {
    return this.items[this.current].media;
  }

  private async go(index: number, seconds: number, play: boolean) {
    const mine = ++this.ticket;
    const move = { play };
    if (index !== this.current) this.media.pause();
    this.moving = move;
    this.kept = seconds;
    this.current = index;
    if (!this.prepared) for (const { media } of this.items) media.prepare?.();
    this.prepared = true;
    if (play) this.coordinator.started(this);
    this.listeners.notify();

    const media = this.media;
    const length = lengthOf(media);
    if (Math.abs(media.currentTime - seconds) > 0.001) {
      await media.seek(length ? Math.min(seconds, length) : seconds);
      if (mine !== this.ticket) return;
    }
    this.shown = index;
    // The length may have been unknown until now.
    const tooShort = lengthOf(media) > 0 && seconds >= lengthOf(media) - END_SLACK;
    if (!tooShort) this.kept = null;
    if (move.play && !tooShort && !media.failed) {
      try {
        await media.play();
      } catch {
        // Paused again before it could start, or it can't be played. Either way, it isn't playing.
      }
      if (mine !== this.ticket) return;
    } else {
      media.pause();
    }
    this.moving = null;
    this.changed(index);
  }

  /** Something happened to a version, by this class or by the user. */
  private changed(index: number) {
    if (index !== this.current) {
      if (!this.items[index].media.paused) this.items[index].media.pause();
      return this.listeners.notify(); // Its length may be known now
    }
    const { playing } = this;
    if (!this.moving) {
      if (this.kept !== null && this.media.currentTime < lengthOf(this.media) - END_SLACK) this.kept = null;
      if (playing && !this.wasPlaying) this.coordinator.started(this);
      if (this.range && (!playing || !within(this.range, this.media.currentTime))) this.range = null;
    }
    this.wasPlaying = playing;
    this.watchEnd();
    this.listeners.notify();
  }

  /** Stops at the end of a timestamp. */
  private watchEnd() {
    clearTimeout(this.timer);
    if (!this.range || this.moving) return;
    const left = this.range.end - this.media.currentTime;
    if (left > 0) {
      this.timer = setTimeout(() => this.watchEnd(), Math.min(END_CHECK_MS, left * 1000));
      return;
    }
    const { end } = this.range;
    this.pause();
    void this.go(this.current, end, false);
  }
}

/** False if the user has moved away from the range by hand. */
const within = (range: { start: number; end: number }, time: number) =>
  time > range.start - 0.5 && time < range.end + 0.5;

const lengthOf = (media: Playable) => (Number.isFinite(media.duration) ? media.duration : 0);

type ElementEvent = "play" | "pause" | "seeked" | "ended" | "loadedmetadata" | "durationchange" | "error";
const EVENTS: ElementEvent[] = ["play", "pause", "seeked", "ended", "loadedmetadata", "durationchange", "error"];

/** Makes an <audio> or <video> element fit `Playable`. */
export function mediaElement(element: HTMLMediaElement): Playable {
  let waiting: { type: ElementEvent; resolve: () => void }[] = [];
  let latestSeek = 0;
  const next = (type: ElementEvent) => new Promise<void>((resolve) => waiting.push({ type, resolve }));
  /** Without a type, nobody waits any longer. */
  const settle = (type?: string) => {
    const done = waiting.filter((w) => !type || type === "error" || w.type === type);
    waiting = waiting.filter((w) => !done.includes(w));
    for (const { resolve } of done) resolve();
  };
  const onEvent = (event: Event) => {
    settle(event.type);
    playable.onchange?.();
  };
  for (const type of EVENTS) element.addEventListener(type, onEvent);

  const playable: Playable = {
    onchange: null,
    play: () => element.play(),
    pause: () => element.pause(),
    async seek(seconds) {
      const mine = ++latestSeek;
      if (element.readyState === 0 && !element.error) {
        element.preload = "auto";
        await next("loadedmetadata");
      }
      if (mine !== latestSeek || element.error) return;
      const arrived = next("seeked");
      element.currentTime = seconds;
      await arrived;
    },
    get currentTime() {
      return element.currentTime;
    },
    get duration() {
      return element.duration;
    },
    get paused() {
      return element.paused;
    },
    get failed() {
      return Boolean(element.error);
    },
    prepare() {
      element.preload = "auto";
    },
    destroy() {
      latestSeek++;
      for (const type of EVENTS) element.removeEventListener(type, onEvent);
      settle();
      element.pause();
      // Ends the download too.
      element.removeAttribute("src");
      element.load();
    },
  };
  return playable;
}
