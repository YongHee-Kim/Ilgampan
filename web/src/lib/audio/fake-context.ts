// A sound context for tests. It follows the rules of the Web Audio specification for the few parts that are used,
// and can tell how loud each file is at any time.
import type { SoundContext } from "./audio-set";
import type { GainParam } from "./envelope";

type Event = { type: "set" | "ramp"; value: number; time: number };

export class FakeParam implements GainParam {
  events: Event[] = [];

  setValueAtTime(value: number, time: number) {
    this.events.push({ type: "set", value, time });
    return this as unknown as AudioParam;
  }
  linearRampToValueAtTime(value: number, time: number) {
    this.events.push({ type: "ramp", value, time });
    return this as unknown as AudioParam;
  }
  cancelScheduledValues(time: number) {
    this.events = this.events.filter((e) => e.time < time);
    return this as unknown as AudioParam;
  }
  at(time: number): number {
    let value = 1;
    let from = 0;
    for (const e of this.events) {
      if (e.time > time) {
        return e.type === "ramp" ? value + ((e.value - value) * (time - from)) / (e.time - from) : value;
      }
      ({ value, time: from } = e);
    }
    return value;
  }
}

export interface FakeBuffer {
  url: string;
  duration: number;
  length: number;
  numberOfChannels: number;
}

class FakeNode {
  to: FakeNode | null = null;
  connect(node: FakeNode) {
    this.to = node;
    return node;
  }
  disconnect() {
    this.to = null;
  }
}

class FakeGain extends FakeNode {
  gain = new FakeParam();
}

export class FakeSource extends FakeNode {
  private value: FakeBuffer | null = null;
  file = "";
  startsAt = Infinity;
  offset = 0;
  stopsAt = Infinity;
  ended = false;
  onended: (() => void) | null = null;

  get buffer() {
    return this.value;
  }
  set buffer(buffer: FakeBuffer | null) {
    this.value = buffer;
    if (buffer) this.file = buffer.url;
  }
  start(at: number, offset: number) {
    this.startsAt = at;
    this.offset = offset;
    this.stopsAt = at + this.value!.duration - offset;
  }
  stop(at: number) {
    this.stopsAt = Math.min(at, this.startsAt + this.value!.duration - this.offset);
  }
}

export class FakeContext {
  currentTime = 1;
  sampleRate = 48_000;
  outputLatency = 0;
  destination = new FakeNode();
  sources: FakeSource[] = [];

  createGain() {
    return new FakeGain();
  }
  createBufferSource() {
    const source = new FakeSource();
    this.sources.push(source);
    return source;
  }
  /** What the code under test sees. */
  get real() {
    return this as unknown as SoundContext;
  }

  /** The files that sound at a time, with their volume and their position. */
  heard(time = this.currentTime) {
    const all: { file: string; volume: number; position: number }[] = [];
    for (const s of this.sources) {
      if (time < s.startsAt || time >= s.stopsAt || !s.to) continue;
      let volume = 1;
      let node: FakeNode | null = s.to;
      for (; node && node !== this.destination; node = node.to) if (node instanceof FakeGain) volume *= node.gain.at(time);
      if (node && volume > 1e-6) all.push({ file: s.file, volume, position: s.offset + time - s.startsAt });
    }
    return all;
  }

  moveTo(time: number) {
    this.currentTime = time;
    for (const s of this.sources) {
      if (s.ended || time < s.stopsAt) continue;
      s.ended = true;
      s.onended?.();
    }
  }
}
