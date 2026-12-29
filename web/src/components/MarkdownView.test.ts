import { fireEvent, render, screen } from "@testing-library/svelte";
import { afterEach, describe, expect, it, vi } from "vitest";
import { playback, type PlaybackSource } from "../lib/playback.svelte";
import { dismissToast, toasts } from "../lib/toast.svelte";
import type { Attachment, MediaType } from "../lib/types";
import MarkdownView from "./MarkdownView.svelte";

const file = (id: number, media_type: MediaType, extra: Partial<Attachment> = {}): Attachment => ({
  id,
  comment_id: 1,
  set: "",
  version: "",
  filename: `file${id}.bin`,
  ext: ".bin",
  mime_type: "",
  size_bytes: 1,
  media_type,
  url: `/api/media/${id}`,
  created_at: "",
  ...extra,
});
const attachments = [
  file(1, "audio", { set: "strikes", version: "new" }),
  file(2, "video"),
  file(3, "other", { filename: "nocturne.mid" }),
  file(4, "image"),
];
const show = (text: string) => render(MarkdownView, { text, attachments });
const buttons = () => screen.queryAllByRole("button").map((b) => b.textContent);

let remove = () => {};
function player(ids: number[]) {
  const source: PlaybackSource = {
    attachmentIds: ids,
    position: () => ({ attachmentId: ids[0], seconds: 0 }),
    playFrom: vi.fn(),
    pause: () => {},
  };
  remove = playback.register(source);
  return source;
}

afterEach(() => {
  remove();
  remove = () => {};
  for (const toast of toasts.items) dismissToast(toast.id);
  vi.unstubAllGlobals();
});

describe("timestamps", () => {
  it("become buttons for audio, video and other files", async () => {
    const source = player([1]);
    const { container } = show("a [1@0:05.2] b [2@0:12.4-0:15][3@61:00] c");
    expect(buttons()).toEqual(["0:05.2 new", "0:12.4–0:15 file2.bin", "61:00 nocturne.mid"]);
    expect(container.textContent?.trim()).toBe("a 0:05.2 new b 0:12.4–0:15 file2.bin61:00 nocturne.mid c");
    await fireEvent.click(screen.getByRole("button", { name: /0:05\.2/ }));
    expect(source.playFrom).toHaveBeenCalledExactlyOnceWith({ attachmentId: 1, start: 5.2, end: null });
    expect(toasts.items).toEqual([]);
  });

  it("pass on the end", async () => {
    const source = player([1, 2]);
    show("**[2@1:12.4-1:15]**");
    await fireEvent.click(screen.getByRole("button"));
    expect(source.playFrom).toHaveBeenCalledWith({ attachmentId: 2, start: 72.4, end: 75 });
  });

  it("tell the user if nothing can play the file", async () => {
    show("[3@0:01]");
    await fireEvent.click(screen.getByRole("button"));
    expect(toasts.items.map((t) => t.text)).toEqual(["Nothing on this page can play nocturne.mid."]);
  });

  it.each([
    ["an unknown file", "[99@0:05]"],
    ["an image", "[4@0:05]"],
    ["an end before the start", "[1@0:15-0:12]"],
    ["a wrong time", "[1@0:75]"],
  ])("stay text for %s", (_name, text) => {
    const { container } = show(text);
    expect(buttons()).toEqual([]);
    expect(container.textContent?.trim()).toBe(text);
  });

  it("stay text in inline code, code blocks and links", () => {
    show("`[1@0:05]` [see [1@0:05]](https://example.com)\n\n[1@0:06](https://example.com)\n\n```\n[1@0:05]\n```");
    expect(buttons()).toEqual(["Copy"]);
  });

  it("work next to brackets that are not a link", () => {
    const { container } = show("[1@0:05](loud)");
    expect(buttons()).toEqual(["0:05 new"]);
    expect(container.textContent).toContain("(loud)");
  });

  it("show a hostile file name as text", () => {
    const name = "<img src=x onerror=alert(1)>";
    const { container } = render(MarkdownView, { text: "[5@0:05]", attachments: [file(5, "audio", { filename: name })] });
    expect(buttons()).toEqual([`0:05 ${name}`]);
    expect(container.querySelector("img")).toBeNull();
  });
});

it("copies a command without the last line break", async () => {
  const writeText = vi.fn(async () => {});
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  show("Run:\n\n```sh\nakbo play a.mid && echo \"<ok>\"\n```");
  await fireEvent.click(screen.getByRole("button", { name: "Copy" }));
  expect(writeText).toHaveBeenCalledExactlyOnceWith('akbo play a.mid && echo "<ok>"');
  expect(await screen.findByRole("button", { name: "Copied" })).toBeTruthy();
});

it("says so if copying fails", async () => {
  vi.stubGlobal("navigator", { clipboard: { writeText: () => Promise.reject(new Error("no")) } });
  show("```\nx\n```");
  await fireEvent.click(screen.getByRole("button", { name: "Copy" }));
  await vi.waitFor(() => expect(toasts.items[0]?.tone).toBe("error"));
});

it("follows changes, but keeps its nodes when only the list object is new", async () => {
  const { container, rerender } = show("one [1@0:05]");
  const paragraph = container.querySelector("p");
  await rerender({ text: "one [1@0:05]", attachments: attachments.map((a) => ({ ...a })) });
  expect(container.querySelector("p")).toBe(paragraph);
  await rerender({ text: "two [1@0:05]", attachments: [] });
  expect(container.textContent?.trim()).toBe("two [1@0:05]");
});
