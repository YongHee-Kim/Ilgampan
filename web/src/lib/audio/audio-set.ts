import {
  endOf,
  Listeners,
  type Coordinator,
  type Player,
  type PlayerVersion,
  type VersionState,
} from "../playback-player";
import type { TimestampRef } from "../timestamps";
import type { BufferPool, Lease } from "./buffer-pool";
import { Envelope } from "./envelope";

/** Seconds that one version takes to fade into another. Too short to notice, long enough to avoid a click. */
export const FADE = 0.02;
/** Seconds between a decision and the sound, so that the audio thread hears of it in time. */
export const LEAD = 0.02;
/** Timers may fire slightly early. */
const TIMER_SLACK = 0.002;

export class SoundError extends Error {
  readonly reason: "download" | "format" | "device";

  constructor(reason: "download" | "format" | "device") {
    super(reason);
    this.name = "SoundError";
    this.reason = reason;
  }
}

/** The parts of an AudioContext that a set uses. An OfflineAudioContext has them too. */
export type SoundContext = Pick<
  BaseAudioContext,
  "currentTime" | "sampleRate" | "destination" | "createGain" | "createBufferSource"
> & { readonly outputLatency?: number };

export interface AudioOutput {
  context(): SoundContext;
  /** Resolves when the context's clock runs. */
  wake(): Promise<void>;
  /** Nothing plays any more, as far as the caller knows. */
  rest(): void;
}

export interface AudioVersion {
  attachmentId: number;
  label: string;
  url: string;
}

/** All versions sounding together from one moment. Only the volumes differ. */
interface Take {
  /** Context time at which `offset` sounds. */
  at: number;
  offset: number;
  stopsAt: number;
  volume: Envelope;
  parts: { source: AudioBufferSourceNode; volume: Envelope }[];
}

/**
 * Plays versions of one sound so that changing between them has no gap.
 *
 * Every version plays all the time on the same clock, and all but one are silent. The position runs to the end of
 * the longest version; a shorter one is silent after its own end. The volume is never changed to match another
 * version, because loudness is part of the review.
 */
export class AudioSet implements Player {
  readonly attachmentIds: readonly number[];
  current = 0;
  error = "";
  element: HTMLElement | null = null;

  private items: { version: AudioVersion; lease: Lease<AudioBuffer>; state: VersionState; duration: number }[];
  private listeners = new Listeners();
  private unregister: () => void;
  /** The position while nothing sounds. */
  private rested = 0;
  private take: Take | null = null;
  private wanted = false;
  /** Where to stop, after a timestamp with an end. */
  private until: number | null = null;
  /** Changes when a start in progress should be dropped. */
  private ticket = 0;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private readonly output: AudioOutput;
  private readonly coordinator: Coordinator;

  constructor(
    versions: readonly AudioVersion[],
    pool: BufferPool<AudioBuffer>,
    output: AudioOutput,
    coordinator: Coordinator,
  ) {
    this.output = output;
    this.coordinator = coordinator;
    this.attachmentIds = versions.map((v) => v.attachmentId);
    this.items = versions.map((version) => ({ version, lease: pool.open(version.url), state: "ok", duration: 0 }));
    this.unregister = coordinator.register(this);
  }

  subscribe = this.listeners.add;

  get versions(): PlayerVersion[] {
    return this.items.map(({ version, state, duration }) => ({
      attachmentId: version.attachmentId,
      label: version.label,
      state,
      duration,
    }));
  }

  get playing(): boolean {
    return this.wanted;
  }

  get loading(): boolean {
    return this.wanted && !this.take;
  }

  get duration(): number {
    return Math.max(...this.items.map((i) => i.duration));
  }

  get time(): number {
    if (!this.take) return this.rested;
    const ctx = this.output.context();
    // Sound reaches the ear a little after the context has made it.
    const heard = ctx.currentTime - (ctx.outputLatency || 0);
    const { at, offset, stopsAt } = this.take;
    return Math.min(offset + Math.max(0, heard - at), stopsAt);
  }

  position() {
    const { version, duration } = this.items[this.current];
    // After the end of a shorter version, its own last moment is the only one that exists in the file.
    return { attachmentId: version.attachmentId, seconds: duration ? Math.min(this.time, duration) : this.time };
  }

  toggle() {
    if (this.wanted) this.pause();
    else this.play();
  }

  play() {
    if (this.wanted) return;
    if (this.duration && this.rested >= this.duration) this.rested = 0;
    this.until = null;
    void this.start();
  }

  pause() {
    if (this.wanted) this.halt(this.time);
  }

  seek(seconds: number) {
    this.until = null;
    this.moveTo(seconds);
    this.coordinator.used(this);
  }

  /** Also starts to play, so one click is enough to hear a version. */
  choose(index: number) {
    const item = this.items[index];
    if (!item || item.state === "unplayable") return;
    const retry = item.state === "missing";
    if (retry) item.state = "ok";
    if (index !== this.current) {
      this.current = index;
      if (this.take && !retry) {
        const at = this.soon();
        // Every version gets a new line, also one that is still fading out. That way they always add up to 1.
        this.take.parts.forEach(({ volume }, i) => volume.rampTo(i === index ? 1 : 0, at, FADE));
      }
      this.listeners.notify();
    }
    if (!this.wanted) this.play();
    else if (retry) {
      if (this.take) this.rested = this.time;
      this.silence();
      void this.start();
    }
  }

  playFrom(ref: TimestampRef) {
    const index = this.attachmentIds.indexOf(ref.attachmentId);
    if (index === -1) return;
    this.silence();
    if (this.items[index].state === "missing") this.items[index].state = "ok";
    this.current = index;
    this.rested = this.duration ? Math.min(ref.start, this.duration) : ref.start;
    this.until = endOf(ref);
    void this.start();
  }

  destroy() {
    this.ticket++;
    if (this.wanted) this.output.rest();
    this.wanted = false;
    this.listeners.clear();
    this.silence();
    for (const { lease } of this.items) lease.close();
    this.unregister();
  }

  private async start() {
    const mine = ++this.ticket;
    this.wanted = true;
    this.error = "";
    this.setBusy(true);
    this.coordinator.started(this);
    this.listeners.notify();

    await this.load();
    if (mine !== this.ticket) return;
    if (this.items[this.current].state !== "ok") return this.halt(this.rested);
    try {
      await this.output.wake();
    } catch {
      if (mine !== this.ticket) return;
      this.error = "The sound couldn't start. Check that this PC has a working sound output.";
      return this.halt(this.rested);
    }
    // The version and position may have changed while waiting. The latest ones count.
    if (mine === this.ticket) this.sound(false);
  }

  private async load() {
    await Promise.all(
      this.items.map(async (item) => {
        if (item.state !== "ok" || item.lease.buffer) return;
        try {
          item.duration = (await item.lease.load()).duration;
        } catch (err) {
          item.state = err instanceof SoundError && err.reason === "format" ? "unplayable" : "missing";
        }
      }),
    );
  }

  /** Starts every version at `rested`. */
  private sound(afterFade: boolean) {
    const end = Math.min(this.until ?? Infinity, this.duration);
    if (this.rested >= end) return this.halt(Math.min(this.rested, this.duration));

    const ctx = this.output.context();
    // Whole samples, so the browser copies them exactly and every version stays aligned.
    const offset = Math.round(this.rested * ctx.sampleRate) / ctx.sampleRate;
    // The very start of a file isn't faded in, because the attack of a note is part of the review.
    // It waits for the old sound to fade out instead.
    const fadeIn = offset > 0;
    const at = this.soon(afterFade && !fadeIn ? FADE : 0);

    const mix = ctx.createGain();
    const volume = new Envelope(mix.gain, fadeIn ? 0 : 1, ctx.currentTime);
    if (fadeIn) volume.rampTo(1, at, FADE);
    mix.connect(ctx.destination);

    let left = 0;
    const parts: Take["parts"] = this.items.map((item, i) => {
      const gain = ctx.createGain();
      const source = ctx.createBufferSource();
      const part = { source, volume: new Envelope(gain.gain, i === this.current ? 1 : 0, ctx.currentTime) };
      const buffer = item.lease.buffer;
      if (!buffer || offset >= buffer.duration) return part; // Silent from here on
      source.buffer = buffer;
      source.connect(gain).connect(mix);
      source.onended = () => {
        source.disconnect();
        gain.disconnect();
        source.buffer = null; // Lets go of the memory, even if the browser keeps the node for a while
        if (--left === 0) mix.disconnect();
      };
      source.start(at, offset);
      left++;
      return part;
    });

    this.take = { at, offset, stopsAt: end, volume, parts };
    if (end < this.duration) this.fadeOut(this.take, Math.max(at + FADE, at + end - offset - FADE));
    this.watchEnd();
    this.listeners.notify();
  }

  private moveTo(seconds: number) {
    const target = Math.max(0, this.duration ? Math.min(seconds, this.duration) : seconds);
    const sounding = this.take !== null;
    this.silence();
    this.rested = target;
    if (sounding) this.sound(true);
    else this.listeners.notify();
  }

  /** Stops, and stays at this position. */
  private halt(position: number) {
    this.ticket++;
    this.wanted = false;
    this.until = null;
    this.rested = position;
    this.silence();
    this.setBusy(false);
    this.output.rest();
    this.listeners.notify();
  }

  private silence() {
    clearTimeout(this.timer);
    if (this.take) this.fadeOut(this.take, this.soon());
    this.take = null;
  }

  private fadeOut(take: Take, time: number) {
    take.volume.rampTo(0, time, FADE);
    for (const { source } of take.parts) if (source.buffer) source.stop(time + FADE);
  }

  /** The sound stops by itself. This only notices it. */
  private watchEnd() {
    clearTimeout(this.timer);
    if (!this.take) return;
    const left = this.take.stopsAt - this.time;
    if (left <= TIMER_SLACK) this.halt(this.take.stopsAt);
    else this.timer = setTimeout(() => this.watchEnd(), Math.max(10, left * 1000));
  }

  private soon(extra = 0): number {
    const { currentTime, sampleRate } = this.output.context();
    return Math.ceil((currentTime + LEAD + extra) * sampleRate) / sampleRate;
  }

  private setBusy(busy: boolean) {
    for (const { lease } of this.items) lease.setBusy(busy);
  }
}
