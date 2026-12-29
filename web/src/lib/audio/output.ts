// The real sound output, shared by every set on the page. Tests use their own.
import { BufferPool } from "./buffer-pool";
import { SoundError, type AudioOutput } from "./audio-set";

const IDLE_MS = 10_000;
const WAKE_MS = 3_000;

let context: AudioContext | null = null;
let idleTimer: ReturnType<typeof setTimeout> | undefined;

/** Made on first use, which is always a click or a key press. Browsers don't allow sound before that. */
const sharedContext = () => (context ??= new AudioContext());

export const output: AudioOutput = {
  context: sharedContext,

  async wake() {
    clearTimeout(idleTimer);
    const ctx = sharedContext();
    if (ctx.state === "running") return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const late = new Promise<never>((_, reject) => {
      // Without a sound device, the browser may wait for ever.
      timer = setTimeout(() => reject(new SoundError("device")), WAKE_MS);
    });
    await Promise.race([ctx.resume(), late]).finally(() => clearTimeout(timer));
  },

  rest() {
    // An open output uses some power and can keep the PC awake.
    clearTimeout(idleTimer);
    idleTimer = setTimeout(() => void context?.suspend(), IDLE_MS);
  },
};

export async function decodeFile(url: string, signal: AbortSignal): Promise<AudioBuffer> {
  let bytes: ArrayBuffer;
  try {
    const res = await fetch(url, { signal });
    if (!res.ok) throw new Error(String(res.status));
    bytes = await res.arrayBuffer();
  } catch {
    throw new SoundError("download");
  }
  signal.throwIfAborted();
  try {
    // This also converts every version to the same sample rate, so they stay aligned to the sample.
    return await sharedContext().decodeAudioData(bytes);
  } catch {
    throw new SoundError("format");
  }
}

export const pool = new BufferPool<AudioBuffer>(decodeFile);
