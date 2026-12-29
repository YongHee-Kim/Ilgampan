/** The parts of an AudioBuffer that the pool needs. */
export interface Decoded {
  readonly length: number;
  readonly numberOfChannels: number;
}

/**
 * How much decoded sound to keep, in bytes.
 *
 * Decoded sound takes 4 bytes per sample and channel: about 19 MB for 50 s of 48 kHz stereo, so 58 MB for a set of
 * three. This keeps the last four sets of that size, or a whole review of short ones, ready to play at once.
 * Decoding a set again takes well under a second, so keeping more gains little.
 */
export const POOL_LIMIT = 256 * 1024 * 1024;

interface Entry<T> {
  users: Set<object>;
  busy: Set<object>;
  buffer: T | null;
  loading: Promise<T> | null;
  abort: AbortController;
  lastUsed: number;
}

/** One user's hold on one file. */
export interface Lease<T> {
  /** Null until loaded, and again after the pool has freed it. */
  readonly buffer: T | null;
  load(): Promise<T>;
  /** A busy file is playing or about to, so it is never freed. */
  setBusy(busy: boolean): void;
  close(): void;
}

/**
 * Decoded files, by address. A file used in two places is decoded once.
 * When they take more than the limit, those used longest ago are freed first.
 */
export class BufferPool<T extends Decoded> {
  private entries = new Map<string, Entry<T>>();
  private uses = 0;
  private readonly decode: (url: string, signal: AbortSignal) => Promise<T>;
  private readonly limit: number;

  constructor(decode: (url: string, signal: AbortSignal) => Promise<T>, limit = POOL_LIMIT) {
    this.decode = decode;
    this.limit = limit;
  }

  get bytes(): number {
    let sum = 0;
    for (const e of this.entries.values()) sum += sizeOf(e.buffer);
    return sum;
  }

  open(url: string): Lease<T> {
    const user = {};
    let entry = this.entries.get(url);
    if (!entry) {
      entry = {
        users: new Set(),
        busy: new Set(),
        buffer: null,
        loading: null,
        abort: new AbortController(),
        lastUsed: 0,
      };
      this.entries.set(url, entry);
    }
    entry.users.add(user);
    const e = entry;

    return {
      get buffer() {
        return e.buffer;
      },
      load: () => this.load(url, e),
      setBusy: (busy) => {
        if (busy && e.users.has(user)) {
          e.busy.add(user);
          e.lastUsed = ++this.uses;
        } else if (e.busy.delete(user)) {
          this.trim();
        }
      },
      close: () => {
        e.busy.delete(user);
        if (!e.users.delete(user) || e.users.size) return;
        e.abort.abort();
        e.buffer = null;
        this.entries.delete(url);
      },
    };
  }

  private load(url: string, e: Entry<T>): Promise<T> {
    e.lastUsed = ++this.uses;
    if (e.buffer) return Promise.resolve(e.buffer);
    e.loading ??= this.decode(url, e.abort.signal)
      .then((buffer) => {
        e.abort.signal.throwIfAborted();
        e.buffer = buffer;
        this.trim();
        return buffer;
      })
      .finally(() => (e.loading = null));
    return e.loading;
  }

  private trim() {
    let bytes = this.bytes;
    const idle = [...this.entries.values()].filter((e) => e.buffer && !e.busy.size);
    idle.sort((a, b) => a.lastUsed - b.lastUsed);
    for (const e of idle) {
      if (bytes <= this.limit) return;
      bytes -= sizeOf(e.buffer);
      e.buffer = null;
    }
  }
}

const sizeOf = (b: Decoded | null) => (b ? b.length * b.numberOfChannels * 4 : 0);
