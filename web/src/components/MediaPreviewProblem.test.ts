import { fireEvent, render, screen } from "@testing-library/svelte";
import { afterEach, expect, it, vi } from "vitest";
import type { Attachment } from "../lib/types";
import ImageCompare from "./ImageCompare.svelte";
import MediaPreview from "./MediaPreview.svelte";

const picture = (id: number, version = ""): Attachment => ({
  id,
  comment_id: 1,
  set: version && "light",
  version,
  filename: `shot${id}.png`,
  ext: ".png",
  mime_type: "image/png",
  size_bytes: 2048,
  media_type: "image",
  url: `/api/media/${id}`,
  created_at: "",
});

/** The board's answer to HEAD: a status, or null if it can't be reached. */
function stubBoard(answer: () => number | null) {
  vi.stubGlobal("fetch", async () => {
    const status = answer();
    if (status === null) throw new TypeError("Failed to fetch");
    return new Response(null, { status });
  });
}
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const fail = (name: string) => fireEvent.error(screen.getByRole("img", { name }));

it("says that the file is missing", async () => {
  stubBoard(() => 404);
  render(MediaPreview, { attachment: picture(1) });
  await fail("shot1.png");
  expect(await screen.findByText("The file is missing from the board.")).toBeTruthy();
  expect(screen.queryByText(/This browser/)).toBeNull();
});

it("says that the browser can't show a file that is there, and offers it", async () => {
  stubBoard(() => 200);
  render(MediaPreview, { attachment: picture(1) });
  await fail("shot1.png");
  expect(await screen.findByText("This browser can't show the file.")).toBeTruthy();
  expect(screen.getByRole("link", { name: "Download shot1.png" })).toBeTruthy();
});

it("says that the board can't be reached, and loads the file again when it can", async () => {
  vi.useFakeTimers();
  let status: number | null = null;
  stubBoard(() => status);
  render(MediaPreview, { attachment: picture(1) });
  await fail("shot1.png");
  await vi.advanceTimersByTimeAsync(0);
  expect(screen.getByText("Can't reach the board to load the file.")).toBeTruthy();

  status = 200;
  await vi.advanceTimersByTimeAsync(3000);
  expect(screen.getByRole("img", { name: "shot1.png" })).toBeTruthy();
  expect(screen.queryByText(/Can't reach/)).toBeNull();
});

it("says which version is missing in a comparison", async () => {
  stubBoard(() => 404);
  render(ImageCompare, { name: "light", versions: [picture(1, "before"), picture(2, "new")] });
  await fail("light, new");
  expect(await screen.findByText("The file for “new” is missing from the board.")).toBeTruthy();
  expect(screen.getByRole("img", { name: "light, before" })).toBeTruthy();
});
