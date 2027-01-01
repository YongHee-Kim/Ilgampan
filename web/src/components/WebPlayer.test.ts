import { cleanup, fireEvent, render, screen } from "@testing-library/svelte";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { playback } from "../lib/playback.svelte";
import type { MountedPlayer } from "../lib/players";
import type { Attachment, WebPlayer as Info } from "../lib/types";
import WebPlayer from "./WebPlayer.svelte";

const akbo: Info = {
  folder: "akbo",
  name: "Akbo",
  version: "akbo_core 0.1.0",
  extensions: [".akbo", ".mml", ".mid"],
  entry_url: "/players/akbo/player.js",
};
const { findPlayer, mountPlayer } = vi.hoisted(() => ({ findPlayer: vi.fn(), mountPlayer: vi.fn() }));
vi.mock("../lib/players", () => ({ findPlayer, mountPlayer }));

const attachment: Attachment = {
  id: 7,
  comment_id: 1,
  set: "",
  version: "",
  filename: "waltz.mml",
  ext: ".mml",
  mime_type: "",
  size_bytes: 1500,
  media_type: "other",
  url: "/api/media/7",
  created_at: "",
};

/** Plays nothing, but says what was asked of it. */
function dummy(warnings: string[] = []) {
  const media = {
    warnings,
    duration: 60,
    currentTime: 0,
    paused: true,
    onchange: null as (() => void) | null,
    play: vi.fn(async () => {
      media.paused = false;
      media.onchange?.();
    }),
    pause: vi.fn(() => {
      media.paused = true;
      media.onchange?.();
    }),
    seek: vi.fn((seconds: number) => {
      media.currentTime = seconds;
      media.onchange?.();
    }),
    destroy: vi.fn(),
  };
  return media satisfies MountedPlayer;
}

beforeEach(() => {
  findPlayer.mockReset().mockResolvedValue(akbo);
  mountPlayer.mockReset();
});
afterEach(cleanup);

it("offers a download when no player takes the file", async () => {
  findPlayer.mockResolvedValue(null);
  render(WebPlayer, { attachment });
  await vi.waitFor(() => expect(findPlayer).toHaveResolved());
  expect(screen.getByRole("link", { name: "Download waltz.mml" })).toHaveProperty("download", "waltz.mml");
  expect(screen.queryByRole("button")).toBeNull();
  expect(mountPlayer).not.toHaveBeenCalled();
});

it("plays with the board's own controls, and doesn't start by itself", async () => {
  const media = dummy();
  mountPlayer.mockResolvedValue(media);
  const { unmount } = render(WebPlayer, { attachment });
  const play = await screen.findByRole("button", { name: "Play waltz.mml" });
  expect(media.play).not.toHaveBeenCalled();
  expect(screen.getByRole("link", { name: "Download waltz.mml" })).toBeTruthy();
  expect(screen.getByText("0:00.0 / 1:00.0")).toBeTruthy();

  await fireEvent.click(play);
  await screen.findByRole("button", { name: "Pause waltz.mml" });
  await fireEvent.change(screen.getByRole("slider"), { target: { value: "12" } });
  await vi.waitFor(() => expect(media.seek).toHaveBeenCalledWith(12));
  await fireEvent.click(screen.getByRole("button", { name: "Pause waltz.mml" }));
  expect(media.paused).toBe(true);

  unmount();
  expect(media.destroy).toHaveBeenCalledOnce();
});

it("gives timestamps to the comment, and plays from them", async () => {
  const media = dummy();
  mountPlayer.mockResolvedValue(media);
  render(WebPlayer, { attachment });
  await screen.findByRole("button", { name: "Play waltz.mml" });
  let text = "";
  const field = playback.registerField((t) => (text += t));
  media.currentTime = 5.2;
  await fireEvent.click(screen.getByRole("button", { name: "Add timestamp" }));
  expect(text).toBe("[7@0:05.2]");
  field.remove();

  expect(playback.playFrom({ attachmentId: 7, start: 30, end: null })).toBe(true);
  await vi.waitFor(() => expect(media.play).toHaveBeenCalled());
  expect(media.seek).toHaveBeenCalledWith(30);
});

it("shows warnings, and hides all but the first when there are many", async () => {
  mountPlayer.mockResolvedValue(dummy(["Line 1: no kazoo", "two", "three", "four", "five"]));
  render(WebPlayer, { attachment });
  expect(await screen.findByText("Line 1: no kazoo")).toBeTruthy();
  expect(screen.getByText("2 more")).toBeTruthy();
});

it("says why a file can't be played, and still offers it", async () => {
  mountPlayer.mockRejectedValue(new Error("Akbo can't play waltz.mml. There are no notes in it"));
  render(WebPlayer, { attachment });
  expect((await screen.findByRole("status")).textContent).toContain("There are no notes in it");
  expect(screen.getByRole("link", { name: "Download waltz.mml" })).toBeTruthy();
  expect(screen.queryByRole("slider")).toBeNull();
});

it("frees a player that opens after the page has moved on", async () => {
  const media = dummy();
  let ready!: (m: unknown) => void;
  mountPlayer.mockReturnValue(new Promise((resolve) => (ready = resolve)));
  const { unmount } = render(WebPlayer, { attachment });
  await vi.waitFor(() => expect(mountPlayer).toHaveBeenCalled());
  unmount();
  ready(media);
  await vi.waitFor(() => expect(media.destroy).toHaveBeenCalledOnce());
});
