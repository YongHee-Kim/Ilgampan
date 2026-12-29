import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mediaElement, MediaSet, type Playable } from "./playback-media";
import { playback } from "./playback.svelte";

/** Plays by the clock of the fake timers. Seeking takes 100 ms. */
class FakeMedia implements Playable {
  paused = true;
  failed = false;
  onchange: (() => void) | null = null;
  destroy = vi.fn();
  prepare = vi.fn();
  duration: number;
  private from = 0;
  private since = 0;

  constructor(duration: number) {
    this.duration = duration;
  }
  get currentTime() {
    const time = this.paused ? this.from : this.from + (Date.now() - this.since) / 1000;
    return Math.min(time, this.duration);
  }
  async play() {
    if (this.failed) throw new Error("NotSupported");
    this.since = Date.now();
    this.paused = false;
    this.onchange?.();
  }
  pause() {
    if (this.paused) return;
    this.from = this.currentTime;
    this.paused = true;
    this.onchange?.();
  }
  async seek(seconds: number) {
    await new Promise((resolve) => setTimeout(resolve, 100));
    this.from = seconds;
    this.since = Date.now();
    this.onchange?.();
  }
}

let sets: MediaSet[] = [];
let nextId = 500;
function make(...durations: number[]) {
  const media = durations.map((d) => new FakeMedia(d));
  const set = new MediaSet(
    media.map((m, i) => ({ attachmentId: nextId++, label: `v${i}`, media: m })),
    playback,
  );
  sets.push(set);
  return { set, media };
}
const run = (seconds: number) => vi.advanceTimersByTimeAsync(seconds * 1000);

beforeEach(() => void vi.useFakeTimers());
afterEach(() => {
  for (const s of sets) s.destroy();
  sets = [];
  vi.useRealTimers();
});

describe("MediaSet", () => {
  it("keeps the position when the version changes, and shows it once it is there", async () => {
    const { set, media } = make(10, 10);
    set.play();
    await run(2);
    set.choose(1);
    expect([set.current, set.shown, set.playing, media[0].paused]).toEqual([1, 0, true, true]);
    expect(set.time).toBeCloseTo(2);
    await run(0.1);
    expect([set.shown, media[1].paused]).toEqual([1, false]);
    await run(1);
    expect(set.time).toBeCloseTo(3);
    expect(media[1].prepare).toHaveBeenCalledTimes(1);
  });

  it("uses the last of several quick clicks", async () => {
    const { set, media } = make(10, 10, 10);
    set.playFrom({ attachmentId: set.attachmentIds[0], start: 4, end: null });
    set.choose(1);
    await run(0.05);
    set.choose(2);
    await run(1);
    expect(media.map((m) => m.paused)).toEqual([true, true, false]);
    expect([set.current, set.shown]).toEqual([2, 2]);
    expect(set.time).toBeCloseTo(4.9); // The seek took the first 0.1 s
  });

  it("stays paused if paused during a change", async () => {
    const { set, media } = make(10, 10);
    set.play();
    await run(1);
    set.choose(1);
    set.pause();
    expect(set.playing).toBe(false);
    await run(1);
    expect(media.every((m) => m.paused)).toBe(true);
    expect([set.shown, set.time]).toEqual([1, 1]);
  });

  it("keeps the position while a shorter version is chosen", async () => {
    const { set } = make(10, 3);
    expect(set.duration).toBe(10);
    set.playFrom({ attachmentId: set.attachmentIds[0], start: 5, end: null });
    await run(1.1);
    set.choose(1);
    await run(1);
    expect(set.playing).toBe(false);
    expect(set.time).toBeCloseTo(6);
    expect(set.position()).toEqual({ attachmentId: set.attachmentIds[1], seconds: 3 });
    set.choose(0);
    expect(set.time).toBeCloseTo(6);
    await run(0.1);
    expect(set.playing).toBe(true);
  });

  it("stops at the end of a timestamp", async () => {
    const { set, media } = make(10, 10);
    set.playFrom({ attachmentId: set.attachmentIds[1], start: 2, end: 3.5 });
    await run(1);
    expect(set.playing).toBe(true);
    await run(2);
    expect(set.playing).toBe(false);
    expect(set.time).toBe(3.5);
    set.play();
    await run(1);
    expect(set.time).toBeCloseTo(4.5);
    expect(media[0].paused).toBe(true);
  });

  it("follows a player with its own buttons", async () => {
    const [a, b] = [make(10), make(10)];
    await a.media[0].play();
    expect(playback.active).toBe(a.set);
    await b.media[0].play();
    expect([playback.active, a.media[0].paused]).toEqual([b.set, true]);

    // Moved away from the range by hand, so its end no longer counts.
    b.set.playFrom({ attachmentId: b.set.attachmentIds[0], start: 1, end: 2 });
    await run(0.5);
    await Promise.all([b.media[0].seek(6), run(0.1)]);
    await run(1);
    expect(b.set.playing).toBe(true);
    expect(b.set.time).toBeCloseTo(7);
  });

  it("skips a version that can't be played", async () => {
    const { set, media } = make(10, 10);
    media[1].failed = true;
    set.choose(1);
    expect(set.current).toBe(0);
    expect(set.versions[1].state).toBe("unplayable");
    media[0].failed = true;
    set.play();
    await run(1);
    expect([set.playing, set.loading]).toEqual([false, false]);
  });

  it("frees every version", () => {
    const { set, media } = make(10, 10);
    set.play();
    set.destroy();
    for (const m of media) expect(m.destroy).toHaveBeenCalled();
    expect(playback.active).toBeNull();
  });
});

describe("mediaElement", () => {
  /** jsdom elements can't play, so this one only sends the events. */
  function element(readyState: number) {
    const audio = document.createElement("audio");
    let time = 0;
    Object.defineProperties(audio, {
      readyState: { get: () => readyState },
      error: { value: null, writable: true },
      currentTime: { get: () => time, set: (t: number) => (time = t) },
      pause: { value: vi.fn() },
      load: { value: vi.fn() },
    });
    return {
      audio,
      fire: (type: string) => audio.dispatchEvent(new Event(type)),
      ready: () => (readyState = 1),
      fail: () => Object.assign(audio, { error: { code: 4 } }),
    };
  }

  it("waits for the length before it seeks", async () => {
    const { audio, fire, ready } = element(0);
    const media = mediaElement(audio);
    const done = vi.fn();
    void media.seek(3)!.then(done);
    expect([audio.preload, audio.currentTime]).toEqual(["auto", 0]);
    ready();
    fire("loadedmetadata");
    await run(0);
    expect(audio.currentTime).toBe(3);
    expect(done).not.toHaveBeenCalled();
    fire("seeked");
    await run(0);
    expect(done).toHaveBeenCalled();
  });

  it("never waits for a file that failed, or that was removed", async () => {
    for (const end of ["error", "destroy"]) {
      const { audio, fire, fail } = element(0);
      const media = mediaElement(audio);
      const seeking = media.seek(3);
      if (end === "error") {
        fail();
        fire("error");
        expect(media.failed).toBe(true);
      } else media.destroy();
      await expect(seeking).resolves.toBeUndefined();
    }
  });
});
