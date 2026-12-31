import { fireEvent, render, screen, waitFor, within } from "@testing-library/svelte";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { getRefs, openLocalFile } from "../lib/api";
import { playback, type PlaybackSource } from "../lib/playback.svelte";
import { clearRefs } from "../lib/refs.svelte";
import { dismissToast, toasts } from "../lib/toast.svelte";
import type { Attachment, IssueRef, MediaType } from "../lib/types";
import MarkdownView from "./MarkdownView.svelte";

vi.mock("../lib/api", async (original) => ({
  ...(await original<typeof import("../lib/api")>()),
  getRefs: vi.fn(),
  openLocalFile: vi.fn(),
}));

const mockedGetRefs = vi.mocked(getRefs);
const mockedOpenLocalFile = vi.mocked(openLocalFile);

/** The id differs from the number, so that a mix-up shows. */
const makeRef = (number: number, extra: Partial<IssueRef> = {}): IssueRef => ({
  id: 1000 + number,
  number,
  project_id: 7,
  title: `Issue ${number}`,
  status: "open",
  project_slug: "board",
  labels: [{ name: "bug", colour: "#d73a4a", description: "Something isn't working" }],
  author: "human",
  agent_name: "",
  created_at: "2026-12-30T10:00:00Z",
  excerpt: `Excerpt for #${number}`,
  ...extra,
});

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
const PROJECT = { projectId: 7, projectSlug: "board" };
const show = (text: string) => render(MarkdownView, { text, attachments, ...PROJECT });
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

beforeEach(() => {
  vi.resetAllMocks();
  clearRefs();
  mockedGetRefs.mockResolvedValue([]);
});

afterEach(() => {
  remove();
  remove = () => {};
  clearRefs();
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

describe("task-list checkboxes", () => {
  it("renders read-only symbols by default when onToggleTask is omitted", () => {
    const { container } = show("- [x] Done item\n- [ ] Open item");
    expect(container.querySelector("input[type='checkbox']")).toBeNull();
    expect(screen.getByRole("img", { name: "Done" }).textContent).toBe("☑");
    expect(screen.getByRole("img", { name: "Not done" }).textContent).toBe("☐");
  });

  it("renders accessible checkboxes and invokes onToggleTask with 0-based index and checked state", async () => {
    const onToggleTask = vi.fn();
    const { rerender } = render(MarkdownView, {
      text: "- [x] First task\n- [ ] Second task",
      attachments: [],
      onToggleTask,
      taskDisabled: false,
    });

    const boxes = screen.getAllByRole<HTMLInputElement>("checkbox");
    expect(boxes).toHaveLength(2);
    expect(boxes[0].checked).toBe(true);
    expect(boxes[1].checked).toBe(false);
    expect(boxes[0].getAttribute("aria-label")).toBe("First task");
    expect(boxes[1].getAttribute("aria-label")).toBe("Second task");

    await fireEvent.click(boxes[1]);
    expect(onToggleTask).toHaveBeenCalledWith(1, true);

    await fireEvent.click(boxes[0]);
    expect(onToggleTask).toHaveBeenCalledWith(0, false);

    // Updating taskDisabled toggles disabled state without replacing the checkbox DOM nodes.
    const firstBox = boxes[0];
    await rerender({
      text: "- [x] First task\n- [ ] Second task",
      attachments: [],
      onToggleTask,
      taskDisabled: true,
    });
    expect(screen.getAllByRole<HTMLInputElement>("checkbox")[0]).toBe(firstBox);
    expect(firstBox.disabled).toBe(true);
  });
});

describe("issue references", () => {
  it("shows a preview card on hover and focus, keeps it open on card hover, and dismisses on Escape", async () => {
    mockedGetRefs.mockResolvedValue([
      makeRef(42, {
        title: "Fix hover preview",
        status: "review",
        excerpt: "Preview card should show labels and excerpt.",
      }),
    ]);

    show("See #42 for details.");
    const link = screen.getByRole("link", { name: "#42" });
    expect(link.getAttribute("href")).toBe("#/issues/board/42");

    await fireEvent.mouseEnter(link);
    const card = await screen.findByRole("tooltip", { name: "Issue #42: Fix hover preview" });
    expect(mockedGetRefs).toHaveBeenCalledExactlyOnceWith({ project_id: 7, numbers: [42] });
    expect(within(card).getByText("#42")).toBeTruthy();
    expect(within(card).getByText("Fix hover preview")).toBeTruthy();
    expect(within(card).getByText("In review")).toBeTruthy();
    expect(within(card).getByText("board")).toBeTruthy();
    expect(within(card).getByText("bug")).toBeTruthy();
    expect(within(card).getByText("Preview card should show labels and excerpt.")).toBeTruthy();

    // Moving pointer from link to the card keeps it open.
    await fireEvent.mouseLeave(link, { relatedTarget: card });
    await fireEvent.mouseEnter(card);
    expect(screen.getByRole("tooltip")).toBeTruthy();

    // Pressing Escape dismisses immediately.
    await fireEvent.keyDown(window, { key: "Escape" });
    expect(screen.queryByRole("tooltip")).toBeNull();

    // Keyboard focus opens the card and blur dismisses it.
    await fireEvent.focus(link);
    expect(await screen.findByRole("tooltip")).toBeTruthy();
    await fireEvent.blur(link);
    expect(screen.queryByRole("tooltip")).toBeNull();
  });

  it("expands standalone #N links in list items and task items while keeping inline mentions compact", async () => {
    mockedGetRefs.mockResolvedValue([
      makeRef(14, { title: "Issue references", status: "in_progress" }),
      makeRef(15, { title: "New issue page", status: "open" }),
      makeRef(16, { title: "Task list toggle", status: "closed" }),
    ]);

    show("- #14\n- [ ] #15\n- See #16 for context");

    await waitFor(() => {
      const link14 = screen.getByRole("link", { name: /Issue references/ });
      expect(link14.getAttribute("href")).toBe("#/issues/board/14");
      expect(link14.textContent).toContain("In progress");
      expect(link14.textContent).toContain("#14");
    });

    const link15 = screen.getByRole("link", { name: /New issue page/ });
    expect(link15.getAttribute("href")).toBe("#/issues/board/15");
    expect(link15.textContent).toContain("Open");
    expect(link15.textContent).toContain("#15");

    // Non-standalone list item stays compact `#16`.
    const link16 = screen.getByRole("link", { name: "#16" });
    expect(link16.textContent).toBe("#16");

    // Expanded standalone link still opens the preview card on hover.
    await fireEvent.mouseEnter(link15);
    expect(await screen.findByRole("tooltip", { name: /#15/ })).toBeTruthy();
  });

  it("shows each project's own #1, and follows a change of project", async () => {
    mockedGetRefs.mockImplementation(async (query) =>
      "numbers" in query ? [makeRef(1, { project_id: query.project_id, title: `Of project ${query.project_id}` })] : [],
    );
    const props = { text: "- #1", attachments: [] };
    const view = render(MarkdownView, { ...props, ...PROJECT });
    const other = render(MarkdownView, { ...props, projectId: 8, projectSlug: "piano" });
    expect((await screen.findByRole("link", { name: /Of project 7/ })).getAttribute("href")).toBe("#/issues/board/1");
    expect((await screen.findByRole("link", { name: /Of project 8/ })).getAttribute("href")).toBe("#/issues/piano/1");

    other.unmount();
    await view.rerender({ projectId: 8, projectSlug: "piano" });
    expect((await screen.findByRole("link", { name: /Of project 8/ })).getAttribute("href")).toBe("#/issues/piano/1");
    expect(screen.getAllByRole("link")).toHaveLength(1);
  });

  it("stays text without a project, and links without cards if only the slug is known", async () => {
    const view = render(MarkdownView, { text: "- #42", attachments: [] });
    expect(screen.queryByRole("link")).toBeNull();
    expect(view.container.textContent?.trim()).toBe("#42");
    await view.rerender({ projectSlug: "board" });
    const link = screen.getByRole("link", { name: "#42" });
    expect(link.getAttribute("href")).toBe("#/issues/board/42");
    await fireEvent.mouseEnter(link);
    await Promise.resolve();
    expect(mockedGetRefs).not.toHaveBeenCalled();
    expect(screen.queryByRole("tooltip")).toBeNull();
  });

  it("replaces exact localImages upload:N placeholders safely outside code", () => {
    const localImages = new Map([["upload:1", "blob:http://localhost/local-1"]]);
    const { container } = render(MarkdownView, {
      text: "![shot.png](upload:1)\n\n`![code.png](upload:1)`\n\n![missing.png](upload:2)\n\n![bad](javascript:alert(1))",
      attachments: [],
      localImages,
    });

    const imgs = [...container.querySelectorAll("img")];
    expect(imgs).toHaveLength(1);
    expect(imgs[0].getAttribute("src")).toBe("blob:http://localhost/local-1");
    expect(imgs[0].getAttribute("alt")).toBe("shot.png");
    expect(container.querySelector("code")?.textContent).toBe("![code.png](upload:1)");
    expect(container.textContent).toContain("![missing.png](upload:2)");
    expect(container.textContent).toContain("![bad](javascript:alert(1))");
  });

  it("renders local:/// links as Local file buttons and tolerates malformed percent-encoding", async () => {
    mockedOpenLocalFile.mockResolvedValue();
    const { container } = render(MarkdownView, {
      text: "Before [clip.mp4](local:///H:/Videos/my%20clip.mp4) middle [bad](local:///C:/x/100%.mp4) after",
      attachments: [],
    });

    // Valid local link becomes a distinct Local file button and opens the decoded Windows path.
    const btn = screen.getByRole("button", { name: /clip\.mp4/ });
    expect(btn.classList.contains("md-local-file")).toBe(true);
    expect(btn.textContent).toContain("Local file");
    await fireEvent.click(btn);
    expect(mockedOpenLocalFile).toHaveBeenCalledWith("H:\\Videos\\my clip.mp4");

    // Malformed percent-encoding does not throw or hide surrounding text.
    expect(container.textContent).toContain("Before");
    expect(container.textContent).toContain("middle");
    expect(container.textContent).toContain("bad");
    expect(container.textContent).toContain("after");
  });
});
