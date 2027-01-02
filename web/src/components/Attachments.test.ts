import { fireEvent, render, screen, within } from "@testing-library/svelte";
import { afterAll, beforeAll, beforeEach, expect, it, vi } from "vitest";
import { playback } from "../lib/playback.svelte";
import type { Attachment } from "../lib/types";
import Attachments from "./Attachments.svelte";

const TYPES = { ".wav": "audio", ".png": "image", ".mp4": "video", ".mid": "other", ".html": "other" } as const;

let nextId = 1;
function file(name: string, set = "", version = ""): Attachment {
  const id = nextId++;
  const ext = name.slice(name.lastIndexOf(".")) as keyof typeof TYPES;
  return {
    id,
    comment_id: 1,
    set,
    version,
    filename: name,
    ext,
    mime_type: "",
    size_bytes: 1_234_567,
    media_type: TYPES[ext],
    url: `/api/media/${id}`,
    created_at: "",
  };
}

const fetched = vi.fn(async () => new Response("", { status: 404 }));

beforeAll(() => {
  // jsdom has no media, no sound and no dialogs.
  vi.spyOn(HTMLMediaElement.prototype, "pause").mockImplementation(() => {});
  vi.spyOn(HTMLMediaElement.prototype, "load").mockImplementation(() => {});
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  vi.stubGlobal("fetch", fetched);
  vi.stubGlobal("AudioContext", class {});
});
beforeEach(() => fetched.mockClear());
afterAll(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const strikes = (set = "strikes C4") => [file("a.wav", set, "before"), file("b.wav", set, "new")];

it("shows a sound set without downloading it, and says when a download failed", async () => {
  render(Attachments, { attachments: strikes() });
  const set = screen.getByRole("region", { name: "strikes C4" });
  const versions = within(set).getByRole("group", { name: "Versions of strikes C4" });
  const [before, after] = within(versions).getAllByRole("button");
  expect([before.ariaPressed, after.ariaPressed]).toEqual(["true", "false"]);
  expect(set.querySelector("audio")).toBeNull();
  expect(fetched).not.toHaveBeenCalled();

  await fireEvent.click(after);
  expect(after.ariaPressed).toBe("true");
  expect(await screen.findByText("“new” couldn't be downloaded. Choose it to try again.")).toBeTruthy();
  expect(fetched).toHaveBeenCalledTimes(2);
  expect(screen.getByRole("button", { name: "Play strikes C4" })).toBeTruthy();
});

it("keeps the player when the same files are fetched again, and frees it when they go", async () => {
  const files = strikes();
  const { rerender } = render(Attachments, { attachments: files });
  await fireEvent.click(screen.getByRole("button", { name: "new" }));
  const { active } = playback;
  expect(active).not.toBeNull();
  await rerender({ attachments: files.map((f) => ({ ...f })) });
  expect(playback.active).toBe(active);
  expect(screen.getByRole("button", { name: "new" }).ariaPressed).toBe("true");
  await rerender({ attachments: [] });
  expect(playback.active).toBeNull();
  expect(playback.playFrom({ attachmentId: files[0].id, start: 0, end: null })).toBe(false);
});

it("can show a set in one place and leave it out in another", () => {
  const attachments = [...strikes(), ...strikes("strikes A3"), file("notes.mid")];
  const only = render(Attachments, { attachments, sets: ["strikes A3"] });
  expect(screen.getAllByRole("region").map((r) => r.ariaLabel ?? r.getAttribute("aria-label"))).toEqual(["strikes A3"]);
  expect(screen.queryByText(/notes.mid/)).toBeNull();
  only.unmount();
  render(Attachments, { attachments, withoutSets: ["strikes A3"] });
  expect(screen.getAllByRole("region").map((r) => r.getAttribute("aria-label"))).toEqual(["strikes C4"]);
  expect(screen.getByText(/notes.mid/)).toBeTruthy();
});

it("splits a set of mixed types", () => {
  const { container } = render(Attachments, {
    attachments: [...strikes("mix"), file("c.png", "mix", "picture"), file("d.mid", "mix", "sheet"), file("e.mp4", "mix", "film")],
  });
  expect(screen.getByRole("group", { name: "Versions of mix" }).children).toHaveLength(2);
  expect(container.querySelectorAll("img, video")).toHaveLength(2);
  expect(screen.getByText("sheet:")).toBeTruthy();
});

it("previews single files, with a link for those that can't be shown", async () => {
  const [wav, mid, png] = [file("one.wav"), file("tune.mid"), file("shot.png")];
  const { container } = render(Attachments, { attachments: [wav, mid, png] });
  const audio = container.querySelector("audio")!;
  expect([audio.preload, audio.controls]).toEqual(["metadata", true]);
  const link = screen.getByRole("link", { name: "Download tune.mid" });
  expect([link.getAttribute("href"), link.getAttribute("download")]).toEqual([mid.url, "tune.mid"]);
  expect(screen.getByText("(1.2 MB)")).toBeTruthy();

  await fireEvent(audio, new Event("play"));
  await fireEvent.error(audio);
  expect(screen.getByRole("link", { name: "Download one.wav" })).toBeTruthy();
  expect(container.querySelector("audio")).toBeNull();

  await fireEvent.click(screen.getByRole("button", { name: "View shot.png at full size" }));
  const dialog = screen.getByRole("dialog", { name: "shot.png" });
  expect(dialog.querySelector("img")!.getAttribute("src")).toBe(png.url);
  await fireEvent(dialog, new Event("close"));
  expect(screen.queryByRole("dialog")).toBeNull();
});

it("compares any two pictures of a set in three ways", async () => {
  const { container } = render(Attachments, {
    attachments: ["one", "two", "three"].map((v) => file(`${v}.png`, "light", v)),
  });
  const shown = () => [...container.querySelectorAll("img")].map((i) => i.alt);
  expect(shown()).toEqual(["light, one", "light, two"]);

  await fireEvent.change(screen.getByLabelText("First version"), { target: { value: "2" } });
  expect(shown()).toEqual(["light, three", "light, two"]);
  await fireEvent.change(screen.getByLabelText("First version"), { target: { value: "1" } });
  expect(shown()).toEqual(["light, two", "light, three"]); // Swapped, never the same twice

  for (const [i, img] of [...container.querySelectorAll("img")].entries()) {
    Object.defineProperties(img, { naturalWidth: { value: 640 + i * 320 }, naturalHeight: { value: 400 } });
    await fireEvent.load(img);
  }
  expect(screen.getByText(/Sizes differ: two 640 × 400, three 960 × 400\. Their shapes differ too/)).toBeTruthy();

  await fireEvent.click(screen.getByRole("button", { name: "Slider" }));
  await fireEvent.input(screen.getByLabelText("Slider in light"), { target: { value: "30" } });
  expect([...container.querySelectorAll("img")].map((i) => i.style.clipPath)).toEqual([
    "inset(0 70% 0 0)",
    "inset(0 0 0 30%)",
  ]);
  await fireEvent.click(screen.getByRole("button", { name: "Onion skin" }));
  await fireEvent.input(screen.getByLabelText("Opacity of three"), { target: { value: "20" } });
  expect(container.querySelectorAll("img")[1].style.opacity).toBe("0.2");
});

it("shows the video of the chosen version", async () => {
  const play = vi.spyOn(HTMLMediaElement.prototype, "play").mockResolvedValue();
  const { container } = render(Attachments, {
    attachments: [file("a.mp4", "film", "before"), file("b.mp4", "film", "after")],
  });
  const hidden = () => [...container.querySelectorAll("video")].map((v) => v.classList.contains("invisible"));
  expect([...container.querySelectorAll("video")].map((v) => v.preload)).toEqual(["metadata", "none"]);
  expect(hidden()).toEqual([false, true]);
  await fireEvent.click(screen.getByRole("button", { name: "after" }));
  await vi.waitFor(() => expect(hidden()).toEqual([true, false]));
  expect(play).toHaveBeenCalledTimes(1);
});

it("shows a sound set on one line without a frame, and frames the others", () => {
  render(Attachments, { attachments: [...strikes(), file("a.png", "view", "before"), file("b.png", "view", "new")] });
  const [sound, pictures] = screen.getAllByRole("region");
  expect(within(sound).getByRole("heading", { name: "strikes C4" })).toBeTruthy();
  expect(within(sound).getByRole("button", { name: "Add timestamp" }).title).toContain("key T");
  expect(sound.classList.contains("border")).toBe(false);
  expect(pictures.classList.contains("border")).toBe(true);
});

it("opens an HTML file in a new tab, and still offers the download", () => {
  render(Attachments, { attachments: [file("report.html")] });
  const open = screen.getByRole<HTMLAnchorElement>("link", { name: "Open report.html" });
  expect(open.target).toBe("_blank");
  expect(open.hasAttribute("download")).toBe(false);
  expect(screen.getByRole<HTMLAnchorElement>("link", { name: "Download report.html" }).download).toBe("report.html");
});
