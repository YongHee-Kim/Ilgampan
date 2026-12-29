import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { playback, type PlaybackSource } from "../playback.svelte";
import { AudioSet, FADE, LEAD, SoundError } from "./audio-set";
import { BufferPool } from "./buffer-pool";
import { FakeContext, type FakeBuffer } from "./fake-context";

const STEP = 0.001;
const RATE = 48_000;

let ctx: FakeContext;
let sets: AudioSet[];
let lengths: Record<string, number>;
/** Files that wait to be let through, so a test can act while they load. */
let gates: Record<string, Promise<void>>;
let failures: Record<string, SoundError>;
let decoded: string[];
let pool: BufferPool<AudioBuffer>;
let wake: () => Promise<void>;
const rest = vi.fn();

beforeEach(() => {
  vi.useFakeTimers();
  ctx = new FakeContext();
  sets = [];
  lengths = { a: 10, b: 10, c: 10 };
  gates = {};
  failures = {};
  decoded = [];
  wake = async () => {};
  rest.mockClear();
  pool = new BufferPool(decode);
});
afterEach(() => {
  for (const s of sets) s.destroy();
  vi.useRealTimers();
});

async function decode(url: string) {
  decoded.push(url);
  await gates[url];
  if (failures[url]) throw failures[url];
  const length = (lengths[url] ?? 10) * RATE;
  const buffer: FakeBuffer = { url, duration: length / RATE, length, numberOfChannels: 2 };
  return buffer as unknown as AudioBuffer;
}

let nextId = 1;
function make(...urls: string[]) {
  const versions = urls.map((url) => ({ attachmentId: nextId++, label: url.toUpperCase(), url }));
  const set = new AudioSet(versions, pool, { context: () => ctx.real, wake: () => wake(), rest }, playback);
  sets.push(set);
  return set;
}

/** Lets pending promises finish, without moving the clock. */
const settle = () => vi.advanceTimersByTimeAsync(0);

/** Moves the sound clock and the timers together, and records what is heard. */
async function run(seconds: number) {
  const heard: ReturnType<FakeContext["heard"]>[] = [];
  for (let i = Math.round(seconds / STEP); i > 0; i--) {
    ctx.moveTo(ctx.currentTime + STEP);
    heard.push(ctx.heard());
    await vi.advanceTimersByTimeAsync(STEP * 1000);
  }
  return heard;
}

const total = (heard: { volume: number }[]) => heard.reduce((sum, h) => sum + h.volume, 0);
const files = (heard = ctx.heard()) => heard.map((h) => h.file);
function gate(url: string) {
  let open = () => {};
  gates[url] = new Promise((resolve) => (open = resolve));
  return () => {
    open();
    return settle();
  };
}

describe("position", () => {
  it("runs, stays while paused, goes on from there, and follows a seek", async () => {
    const set = make("a", "b");
    expect([set.time, set.duration, set.playing]).toEqual([0, 0, false]);
    set.play();
    await settle();
    await run(LEAD + 2);
    expect(set.time).toBeCloseTo(2, 2);
    expect(ctx.heard()[0].position).toBeCloseTo(set.time, 6);

    set.pause();
    const paused = set.time;
    await run(1);
    expect(set.time).toBe(paused);
    expect(ctx.heard()).toEqual([]);

    set.play();
    await settle();
    await run(LEAD + 1);
    expect(set.time).toBeCloseTo(3, 2);

    set.seek(7);
    expect(set.time).toBe(7);
    await run(LEAD + FADE + 1);
    expect(set.time).toBeCloseTo(8 + FADE, 2);
    expect(ctx.heard()).toEqual([{ file: "a", volume: 1, position: expect.closeTo(set.time, 6) }]);
  });

  it("is what is heard, not what is already sent to the sound device", async () => {
    ctx.outputLatency = 0.2;
    const set = make("a");
    set.play();
    await settle();
    await run(0.1);
    expect(set.time).toBe(0); // Still on its way to the ear
    await run(1);
    expect(set.time).toBeCloseTo(1.1 - LEAD - 0.2, 2);
    set.pause();
    expect(set.time).toBeCloseTo(1.1 - LEAD - 0.2, 2);
  });

  it("starts every version on the same whole sample", async () => {
    ctx.currentTime = 1.23456789;
    const set = make("a", "b", "c");
    set.playFrom({ attachmentId: set.attachmentIds[1], start: 3.3333333, end: null });
    await settle();
    expect(ctx.sources).toHaveLength(3);
    for (const s of ctx.sources) {
      expect(s.startsAt).toBe(ctx.sources[0].startsAt);
      expect(s.offset).toBe(ctx.sources[0].offset);
      expect(s.startsAt * RATE).toBeCloseTo(Math.round(s.startsAt * RATE), 6);
      expect(s.offset * RATE).toBeCloseTo(Math.round(s.offset * RATE), 6);
    }
  });

  it("stops at the end, and starts again from the beginning", async () => {
    lengths.a = 1;
    const set = make("a");
    set.play();
    await settle();
    await run(1.1);
    expect([set.playing, set.time]).toEqual([false, 1]);
    set.play();
    await settle();
    await run(LEAD + 0.1);
    expect(set.time).toBeCloseTo(0.1, 2);
  });

  it("doesn't fade in the attack at the very start, and doesn't overlap it with the old sound", async () => {
    const set = make("a");
    set.play();
    await settle();
    const first = (await run(LEAD + 0.01)).filter((h) => h.length);
    expect(first.every((h) => h[0].volume === 1)).toBe(true);

    await run(3);
    set.seek(0);
    const heard = await run(0.2);
    expect(Math.max(...heard.map(total))).toBeLessThanOrEqual(1 + 1e-9);
    expect(ctx.heard()[0].position).toBeCloseTo(0.2 - LEAD - FADE, 2);
  });
});

describe("switching", () => {
  it("keeps the position, with one steady level and no gap", async () => {
    const set = make("a", "b", "c");
    set.play();
    await settle();
    await run(1);
    const steps = [];
    for (const i of [1, 2, 0, 2, 1]) {
      set.choose(i);
      steps.push(...(await run(0.3)));
    }
    // Rapid clicks, each in the middle of the last fade.
    for (const i of [0, 1, 2, 0, 2]) {
      set.choose(i);
      steps.push(...(await run(0.007)));
    }
    steps.push(...(await run(0.1)));

    let last = 1 - LEAD;
    for (const heard of steps) {
      expect(total(heard)).toBeCloseTo(1, 9);
      for (const h of heard) expect(h.position).toBeCloseTo(last + STEP, 6);
      last = heard[0].position;
    }
    expect(files()).toEqual(["c"]);
    expect(set.position().attachmentId).toBe(set.attachmentIds[2]);
    expect(ctx.sources).toHaveLength(3); // Nothing was started again
  });

  it("starts to play when a version is chosen while paused", async () => {
    const set = make("a", "b");
    set.choose(1);
    expect([set.current, set.playing]).toEqual([1, true]);
    await settle();
    await run(0.1);
    expect(files()).toEqual(["b"]);
    set.choose(8); // There is no ninth version
    expect(set.current).toBe(1);
  });
});

describe("different lengths", () => {
  it("goes on in silence after a shorter version, so a longer one can still be chosen", async () => {
    lengths = { a: 1, b: 3 };
    const set = make("a", "b");
    set.play();
    await settle();
    expect(set.duration).toBe(3);
    await run(LEAD + 1.5);
    expect(ctx.heard()).toEqual([]);
    expect(set.playing).toBe(true);
    expect(set.time).toBeCloseTo(1.5, 2);
    expect(set.position().seconds).toBe(1); // The file has nothing later

    set.choose(1);
    await run(0.1);
    expect(ctx.heard()).toEqual([{ file: "b", volume: 1, position: expect.closeTo(1.6, 2) }]);
    set.choose(0);
    await run(0.1);
    expect(ctx.heard()).toEqual([]);
    await run(2);
    expect([set.playing, set.time]).toEqual([false, 3]);
  });

  it("can start after the end of a shorter version", async () => {
    lengths = { a: 1, b: 3 };
    const set = make("a", "b");
    set.choose(1);
    await settle();
    set.seek(2);
    await run(0.1);
    expect(files()).toEqual(["b"]);
    expect(ctx.sources.filter((s) => s.startsAt !== Infinity)).toHaveLength(3); // Two at first, then only "b"
  });
});

describe("while loading", () => {
  it("downloads nothing until the first use", async () => {
    make("a", "b");
    await settle();
    expect(decoded).toEqual([]);
  });

  it("uses the last of several quick clicks", async () => {
    const open = gate("b");
    const set = make("a", "b", "c");
    set.choose(1);
    set.choose(2);
    set.choose(0);
    set.choose(2);
    await settle();
    expect([set.playing, set.loading]).toEqual([true, true]);
    expect(ctx.sources).toHaveLength(0);
    await open();
    expect(set.loading).toBe(false);
    await run(0.1);
    expect(files()).toEqual(["c"]);
    expect(decoded.sort()).toEqual(["a", "b", "c"]);
  });

  it("stays silent if paused before it is ready, and can start again", async () => {
    const open = gate("a");
    const set = make("a");
    set.play();
    set.pause();
    set.play();
    set.pause();
    await open();
    expect([set.playing, ctx.sources.length]).toEqual([false, 0]);
    set.play();
    await settle();
    await run(0.1);
    expect(files()).toEqual(["a"]);
    expect(ctx.sources).toHaveLength(1);
  });

  it("stays silent if removed before it is ready", async () => {
    const open = gate("a");
    const set = make("a");
    set.play();
    set.destroy();
    await open();
    expect(ctx.sources).toHaveLength(0);
    expect(pool.bytes).toBe(0);
  });

  it("goes to the position asked for last", async () => {
    const open = gate("a");
    const set = make("a");
    const [id] = set.attachmentIds;
    set.playFrom({ attachmentId: id, start: 2, end: 3 });
    set.playFrom({ attachmentId: id, start: 5, end: null });
    expect(set.time).toBe(5);
    await open();
    await run(LEAD + 2);
    expect(set.time).toBeCloseTo(7, 2);
  });
});

describe("failures", () => {
  it("plays the others if one can't be played", async () => {
    failures.b = new SoundError("format");
    const set = make("a", "b", "c");
    set.play();
    await settle();
    expect(set.versions.map((v) => v.state)).toEqual(["ok", "unplayable", "ok"]);
    set.choose(1);
    expect(set.current).toBe(0);
    set.choose(2);
    await run(0.1);
    expect(files()).toEqual(["c"]);
  });

  it("stops if the version asked for failed, and tries again when it is chosen", async () => {
    failures.a = new SoundError("download");
    const set = make("a", "b");
    set.play();
    await settle();
    expect([set.playing, set.versions[0].state]).toEqual([false, "missing"]);

    set.choose(1);
    await settle();
    await run(LEAD + 1);
    expect(files()).toEqual(["b"]);
    expect(decoded).toEqual(["a", "b"]); // It isn't tried again without being asked

    delete failures.a;
    set.choose(0);
    await settle();
    await run(LEAD + FADE);
    expect(files()).toEqual(["a"]);
    expect(set.time).toBeCloseTo(1 + FADE, 2);
  });

  it("says so if there is no sound device", async () => {
    wake = () => Promise.reject(new SoundError("device"));
    const set = make("a");
    set.play();
    await settle();
    expect(set.playing).toBe(false);
    expect(set.error).toContain("sound output");
    wake = async () => {};
    set.play();
    expect(set.error).toBe("");
  });
});

describe("playFrom", () => {
  it("chooses the version, plays the range and stops exactly at its end", async () => {
    const set = make("a", "b");
    set.playFrom({ attachmentId: set.attachmentIds[1], start: 2, end: 2.5 });
    await settle();
    const heard = (await run(1)).flat();
    expect(new Set(files(heard))).toEqual(new Set(["b"]));
    expect(heard[0].position).toBeCloseTo(2, 2);
    expect(heard.at(-1)!.position).toBeCloseTo(2.5, 2);
    expect(heard.at(-1)!.position).toBeLessThanOrEqual(2.5);
    expect(set.playing).toBe(false);
    expect(set.time).toBe(2.5);

    set.play(); // Goes on, without the old end
    await settle();
    await run(1);
    expect(set.time).toBeCloseTo(3.5 - LEAD, 2);
  });

  it("forgets the end after a seek, but not after a change of version", async () => {
    const set = make("a", "b");
    const ref = { attachmentId: set.attachmentIds[0], start: 2, end: 3 };
    set.playFrom(ref);
    await settle();
    await run(0.5);
    set.choose(1);
    await run(1);
    expect([set.playing, set.time]).toEqual([false, 3]);

    set.playFrom(ref);
    await settle();
    await run(0.5);
    set.seek(2.8);
    await run(1);
    expect(set.time).toBeCloseTo(3.8 - LEAD, 2);
  });

  it("copes with times outside the file", async () => {
    const set = make("a");
    const [attachmentId] = set.attachmentIds;
    set.playFrom({ attachmentId, start: 99, end: 100 });
    await settle();
    expect([set.playing, set.time]).toEqual([false, 10]);
    set.playFrom({ attachmentId, start: 9.5, end: 99 });
    await settle();
    await run(1);
    expect([set.playing, set.time]).toEqual([false, 10]);
    set.playFrom({ attachmentId, start: 3, end: 1 }); // Not a real range
    await settle();
    await run(1);
    expect(set.playing).toBe(true);
  });
});

describe("on a page", () => {
  it("plays one set at a time", async () => {
    const [a, b] = [make("a"), make("b")];
    a.play();
    await settle();
    await run(0.5);
    b.play();
    expect([a.playing, playback.active]).toEqual([false, b]);
    await settle();
    await run(0.1);
    expect(files()).toEqual(["b"]);
  });

  it("lets a set be paused by another one while it loads", async () => {
    const open = gate("a");
    const [a, b] = [make("a"), make("b")];
    a.play();
    b.play();
    await open();
    await run(0.1);
    expect(files()).toEqual(["b"]);
  });

  it("frees old sets, and decodes them again at the same position", async () => {
    const perFile = 10 * RATE * 2 * 4;
    pool = new BufferPool(decode, 4 * perFile);
    const all = [make("a", "b"), make("c", "d"), make("e", "f")];
    for (const set of all) {
      set.play();
      await settle();
      await run(LEAD + 1);
      expect(pool.bytes).toBeLessThanOrEqual(4 * perFile);
    }
    expect(decoded).toEqual(["a", "b", "c", "d", "e", "f"]);
    all[1].play();
    await settle();
    expect(decoded).toHaveLength(6); // Still there
    all[0].play();
    await settle();
    expect(decoded.slice(6)).toEqual(["a", "b"]);
    await run(LEAD + 1);
    expect(all[0].time).toBeCloseTo(2, 2);
  });

  it("lets go of the sound when removed", async () => {
    const set = make("a", "b");
    set.play();
    await settle();
    await run(0.5);
    set.destroy();
    expect(pool.bytes).toBe(0);
    await run(0.1);
    expect(ctx.heard()).toEqual([]);
    expect(ctx.sources.every((s) => s.buffer === null)).toBe(true);
    expect(playback.active).toBeNull();
    expect(rest).toHaveBeenCalled();
  });

  it("gives the timestamp of the version heard", async () => {
    const insert = vi.fn();
    const field = playback.registerField(insert);
    const set = make("a", "b");
    set.playFrom({ attachmentId: set.attachmentIds[1], start: 5.2, end: null });
    const source: PlaybackSource = set;
    expect(source.position()).toEqual({ attachmentId: set.attachmentIds[1], seconds: 5.2 });
    playback.insertTimestamp();
    expect(insert).toHaveBeenCalledWith(`[${set.attachmentIds[1]}@0:05.2]`);
    field.remove();
  });
});
