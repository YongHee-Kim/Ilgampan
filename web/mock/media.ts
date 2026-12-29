// Small media files made in code, so the repository holds no binaries.
import { crc32, deflateSync } from "node:zlib";

const RATE = 22_050;
const SECONDS = 5;
export type Voice = "before" | "new" | "real piano";

/** The same five notes in three clearly different voices, all the same length. */
export function makeWav(voice: Voice): Buffer {
  const mix = new Float64Array(RATE * SECONDS);
  const notes = [261.63, 329.63, 392.0, 523.25, 261.63];
  notes.forEach((freq, i) => addNote(mix, Math.round(i * 0.7 * RATE), freq, voice));

  let peak = 0;
  for (const v of mix) peak = Math.max(peak, Math.abs(v));
  const fade = RATE * 0.05;
  const data = Buffer.alloc(mix.length * 2);
  mix.forEach((v, i) => {
    const end = Math.min(1, (mix.length - i) / fade);
    data.writeInt16LE(Math.round((v / peak) * 0.7 * end * 32767), i * 2);
  });

  const header = Buffer.alloc(44);
  header.write("RIFF", 0);
  header.writeUInt32LE(36 + data.length, 4);
  header.write("WAVEfmt ", 8);
  header.writeUInt32LE(16, 16);
  header.writeUInt16LE(1, 20); // PCM
  header.writeUInt16LE(1, 22); // Mono
  header.writeUInt32LE(RATE, 24);
  header.writeUInt32LE(RATE * 2, 28);
  header.writeUInt16LE(2, 32);
  header.writeUInt16LE(16, 34);
  header.write("data", 36);
  header.writeUInt32LE(data.length, 40);
  return Buffer.concat([header, data]);
}

function addNote(mix: Float64Array, start: number, freq: number, voice: Voice) {
  // "before" is a dull, short sine. "new" has harmonics. "real piano" adds
  // stretched partials, paired strings and a hammer knock.
  const { partials, decay, stretch, strings, knock } = {
    before: { partials: 1, decay: 7, stretch: 0, strings: [1], knock: 0 },
    new: { partials: 5, decay: 2.5, stretch: 0, strings: [1], knock: 0 },
    "real piano": { partials: 9, decay: 1.2, stretch: 0.0004, strings: [0.9994, 1.0007], knock: 0.5 },
  }[voice];
  let seed = 1;
  for (let i = start; i < mix.length; i++) {
    const t = (i - start) / RATE;
    let v = 0;
    for (let n = 1; n <= partials; n++) {
      const f = freq * n * Math.sqrt(1 + stretch * n * n);
      const level = Math.exp(-t * decay * (0.7 + 0.3 * n)) / n;
      for (const s of strings) v += (level * Math.sin(2 * Math.PI * f * s * t)) / strings.length;
    }
    if (knock && t < 0.06) {
      seed = (seed * 16807) % 2147483647;
      v += knock * (seed / 1073741823.5 - 1) * Math.exp(-t * 90);
    }
    mix[i] += v * Math.min(1, t / 0.004);
  }
}

type Rgb = [number, number, number];

/** One landscape in two versions: "after" is larger, warmer, and adds a tower and a second hill. */
export function makePng(version: "before" | "after"): Buffer {
  const after = version === "after";
  const [width, height] = after ? [960, 600] : [640, 400];
  const raw = Buffer.alloc((width * 3 + 1) * height); // Each row starts with filter byte 0.
  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width; x++) {
      const c = scene(x / width, y / height, after);
      raw.set(c, y * (width * 3 + 1) + 1 + x * 3);
    }
  }
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(width, 0);
  ihdr.writeUInt32BE(height, 4);
  ihdr.set([8, 2, 0, 0, 0], 8); // 8-bit RGB
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk("IHDR", ihdr),
    chunk("IDAT", deflateSync(raw)),
    chunk("IEND", Buffer.alloc(0)),
  ]);
}

function scene(x: number, y: number, after: boolean): Rgb {
  const nearHill = 0.78 + 0.05 * Math.sin(x * 7);
  const farHill = 0.6 + 0.09 * Math.sin(x * 5 + 1.5);
  if (y > nearHill) return after ? [52, 88, 62] : [70, 110, 70];
  if (after && x > 0.2 && x < 0.25 && y > 0.42) return [92, 66, 74];
  if (after && y > farHill) return [112, 104, 134];
  const [sunX, sunY] = after ? [0.72, 0.4] : [0.72, 0.25];
  if (Math.hypot((x - sunX) * 1.6, y - sunY) < 0.1) return after ? [255, 214, 140] : [255, 250, 215];
  const mix = (a: number, b: number) => Math.round(a + (b - a) * y);
  return after ? [mix(88, 255), mix(84, 176), mix(142, 120)] : [mix(96, 206), mix(156, 228), mix(214, 244)];
}

function chunk(type: string, data: Buffer): Buffer {
  const body = Buffer.concat([Buffer.from(type, "latin1"), data]);
  const out = Buffer.alloc(body.length + 8);
  out.writeUInt32BE(data.length, 0);
  body.copy(out, 4);
  out.writeUInt32BE(crc32(body), body.length + 4);
  return out;
}

/** A valid four-note file. The board can't play .mid without a web player. */
export function makeMidi(): Buffer {
  const events: number[] = [];
  for (const note of [60, 64, 67, 72]) events.push(0, 0x90, note, 96, 96, 0x80, note, 0);
  events.push(0, 0xff, 0x2f, 0);
  const header = Buffer.from([0, 0, 0, 6, 0, 0, 0, 1, 0, 96]);
  const length = Buffer.alloc(4);
  length.writeUInt32BE(events.length);
  return Buffer.concat([Buffer.from("MThd"), header, Buffer.from("MTrk"), length, Buffer.from(events)]);
}
