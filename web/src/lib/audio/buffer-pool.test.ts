import { describe, expect, it, vi } from "vitest";
import { BufferPool, type Decoded } from "./buffer-pool";

/** Each file takes 100 bytes. */
const file = (): Decoded => ({ length: 25, numberOfChannels: 1 });

function setup(limit: number) {
  const decode = vi.fn(async (_url: string, _signal: AbortSignal) => file());
  return { decode, pool: new BufferPool(decode, limit) };
}

describe("BufferPool", () => {
  it("decodes a file once, even if two users ask for it", async () => {
    const { decode, pool } = setup(1000);
    const [a, b] = [pool.open("x"), pool.open("x")];
    expect(decode).not.toHaveBeenCalled();
    const [x, y] = await Promise.all([a.load(), b.load()]);
    expect(x).toBe(y);
    expect(decode).toHaveBeenCalledTimes(1);

    a.close();
    expect(b.buffer).toBe(x);
    b.close();
    expect(pool.bytes).toBe(0);
  });

  it("frees the files used longest ago when there are too many", async () => {
    const { decode, pool } = setup(300);
    const leases = ["a", "b", "c", "d"].map((url) => pool.open(url));
    for (const l of leases.slice(0, 3)) await l.load();
    await leases[0].load(); // Used again, so "b" is now the oldest
    await leases[3].load();

    expect(leases.map((l) => l.buffer !== null)).toEqual([true, false, true, true]);
    expect(pool.bytes).toBe(300);
    await leases[1].load();
    expect(decode).toHaveBeenCalledTimes(5);
  });

  it("keeps busy files over the limit, and frees them afterwards", async () => {
    const { pool } = setup(150);
    const leases = ["a", "b", "c"].map((url) => pool.open(url));
    for (const l of leases) l.setBusy(true);
    await Promise.all(leases.map((l) => l.load()));
    expect(pool.bytes).toBe(300);
    for (const l of leases) l.setBusy(false);
    expect(pool.bytes).toBe(100);
  });

  it("drops a download when the last user leaves", async () => {
    let finish = (_: Decoded) => {};
    let signal: AbortSignal | undefined;
    const pool = new BufferPool((_url, s) => {
      signal = s;
      return new Promise<Decoded>((resolve) => (finish = resolve));
    }, 1000);
    const lease = pool.open("a");
    const loading = lease.load();
    lease.close();
    expect(signal?.aborted).toBe(true);
    finish(file());
    await expect(loading).rejects.toThrow();
    expect(pool.bytes).toBe(0);
  });

  it("tries again after a failure", async () => {
    const decode = vi.fn(async () => file()).mockRejectedValueOnce(new Error("offline"));
    const lease = new BufferPool(decode, 1000).open("a");
    await expect(lease.load()).rejects.toThrow("offline");
    await expect(lease.load()).resolves.toBeTruthy();
  });
});
