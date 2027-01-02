import { fireEvent, render, screen } from "@testing-library/svelte";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { ApiError, checkForUpdate, getUpdate, installUpdate } from "../lib/api";
import type { UpdateStatus } from "../lib/types";
import BoardUpdate from "./BoardUpdate.svelte";

vi.mock("../lib/api", async (original) => ({
  ...(await original<typeof import("../lib/api")>()),
  checkForUpdate: vi.fn(),
  getUpdate: vi.fn(),
  installUpdate: vi.fn(),
}));

const idle: UpdateStatus = {
  version: "v1.0.0",
  can_update: true,
  latest: "",
  notes_url: "",
  available: false,
  state: "idle",
  downloaded: 0,
  total: 0,
  error: "",
};
const found: UpdateStatus = { ...idle, latest: "v1.1.0", notes_url: "https://github.com/x", available: true };
const button = (name: string) => screen.findByRole("button", { name });
const silent = () => new ApiError(0, "Can't reach the board.");

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  vi.mocked(getUpdate).mockReset().mockResolvedValue(idle);
  vi.mocked(installUpdate).mockResolvedValue({ ...found, state: "downloading" });
});
afterEach(() => vi.useRealTimers());

async function installs() {
  vi.mocked(checkForUpdate).mockResolvedValue(found);
  const reload = vi.fn();
  render(BoardUpdate, { reload });
  await fireEvent.click(await button("Check for updates"));
  await fireEvent.click(await button("Update and restart"));
  return reload;
}

it("checks only when asked", async () => {
  vi.mocked(checkForUpdate).mockResolvedValue(idle);
  render(BoardUpdate);
  await button("Check for updates");
  expect(checkForUpdate).not.toHaveBeenCalled();
  await fireEvent.click(await button("Check for updates"));
  await screen.findByText("There is no release yet.");
  expect(screen.queryByRole("button", { name: "Update and restart" })).toBeNull();
});

it("doesn't offer to replace a copy that was built here", async () => {
  vi.mocked(getUpdate).mockResolvedValue({ ...idle, version: "dev", can_update: false });
  render(BoardUpdate);
  await screen.findByText("built on this PC");
  expect(screen.queryByRole("button")).toBeNull();
});

it("loads the page again once the new version answers", async () => {
  const reload = await installs();
  vi.mocked(getUpdate)
    .mockResolvedValueOnce({ ...found, state: "restarting" })
    .mockRejectedValueOnce(silent())
    .mockResolvedValue({ ...idle, version: "v1.1.0" });
  await vi.advanceTimersByTimeAsync(1100);
  await screen.findByText("Restarting with v1.1.0…");
  expect(reload).not.toHaveBeenCalled();
  await vi.advanceTimersByTimeAsync(600);
  expect(reload).toHaveBeenCalledOnce();
});

it("says if the old version came back, or if nothing did", async () => {
  await installs();
  vi.mocked(getUpdate).mockRejectedValueOnce(silent()).mockResolvedValue(idle);
  await vi.advanceTimersByTimeAsync(1100);
  await screen.findByText("The new version didn't start, so the old one is running again.");

  await fireEvent.click(await button("Check for updates"));
  await fireEvent.click(await button("Update and restart"));
  vi.mocked(getUpdate).mockRejectedValue(silent());
  await vi.advanceTimersByTimeAsync(62_000);
  await screen.findByText("The board didn't come back. Start Ilgampan.exe again.");
});

it("shows why a download failed", async () => {
  const reload = await installs();
  vi.mocked(getUpdate).mockResolvedValue({ ...found, state: "error", error: "The update failed." });
  await vi.advanceTimersByTimeAsync(600);
  await screen.findByText("The update failed.");
  await button("Update and restart");
  expect(reload).not.toHaveBeenCalled();
});
