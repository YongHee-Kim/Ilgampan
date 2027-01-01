import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { findPlayer, mountPlayer } from "./players";
import type { WebPlayer } from "./types";

const akbo: WebPlayer = {
  folder: "akbo",
  name: "Akbo",
  version: "akbo_core 0.1.0 (abc+)",
  extensions: [".akbo", ".mid"],
  entry_url: "/players/akbo/player.js",
};
const fetched = vi.fn();
const answer = (body: unknown, status = 200) => new Response(typeof body === "string" ? body : JSON.stringify(body), { status });
let now = 1_000_000;

beforeEach(() => {
  now += 60_000; // The list kept by the test before is out of date.
  vi.spyOn(Date, "now").mockImplementation(() => now);
  vi.stubGlobal("fetch", fetched.mockReset());
});
afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

it("asks for the players once for all files of a page, and again later", async () => {
  fetched.mockImplementation(async () => answer([akbo]));
  expect(await Promise.all([findPlayer({ ext: ".mid" }), findPlayer({ ext: ".AKBO" }), findPlayer({ ext: ".zip" })])).toEqual([
    akbo,
    akbo,
    null,
  ]);
  expect(fetched).toHaveBeenCalledTimes(1);
  now += 6000;
  await findPlayer({ ext: ".mid" });
  expect(fetched).toHaveBeenCalledTimes(2);
});

it("finds no player when the board doesn't answer", async () => {
  fetched.mockRejectedValue(new TypeError("offline"));
  expect(await findPlayer({ ext: ".mid" })).toBeNull();
});

const file = { url: "/api/media/7", filename: "waltz.mid" };
const element = {} as HTMLElement;

it("gives the player the name and the bytes, and its version in the address", async () => {
  fetched.mockResolvedValue(answer("MThd"));
  const mounted = {};
  const mount = vi.fn(async () => mounted);
  const load = vi.fn(async () => ({ mount }) as never);
  expect(await mountPlayer(akbo, file, element, load)).toBe(mounted);
  expect(load).toHaveBeenCalledWith("/players/akbo/player.js?v=akbo_core%200.1.0%20(abc%2B)");
  const [, given] = mount.mock.calls[0] as unknown as [HTMLElement, { name: string; bytes: ArrayBuffer }];
  expect(given.name).toBe("waltz.mid");
  expect(new TextDecoder().decode(given.bytes)).toBe("MThd");
});

it("says what couldn't be loaded", async () => {
  const load = async () => ({ mount: vi.fn() }) as never;
  fetched.mockResolvedValueOnce(answer("", 404));
  await expect(mountPlayer(akbo, file, element, load)).rejects.toThrow("The file is missing from the board.");
  fetched.mockResolvedValueOnce(answer("", 500));
  await expect(mountPlayer(akbo, file, element, load)).rejects.toThrow("couldn't read");
  fetched.mockRejectedValueOnce(new TypeError("offline"));
  await expect(mountPlayer(akbo, file, element, load)).rejects.toThrow("Can't reach the board");
  fetched.mockResolvedValueOnce(answer("MThd"));
  await expect(mountPlayer(akbo, file, element, () => Promise.reject(new Error("x")))).rejects.toThrow("The player Akbo couldn't be loaded.");
});
