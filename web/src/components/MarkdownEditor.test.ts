import { fireEvent, render, screen, waitFor, within } from "@testing-library/svelte";
import { createRawSnippet, tick } from "svelte";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ApiError } from "../lib/api";
import { DraftStore, drafts, temporaryDraft } from "../lib/drafts.svelte";
import { playback, type PlaybackSource } from "../lib/playback.svelte";
import { dismissToast, toasts } from "../lib/toast.svelte";
import type { Attachment, MediaType } from "../lib/types";
import IssueDetailField from "./IssueDetailField.svelte";
import MarkdownEditor from "./MarkdownEditor.svelte";
import { enterEdit, toolEdit } from "./MarkdownEditorEdits";
import { redoPast, undoPast } from "./MarkdownEditorUndo";

const makeAttachment = (
  id: number,
  filename: string,
  media_type: MediaType = "image",
  extra: Partial<Attachment> = {},
): Attachment => ({
  id,
  comment_id: null,
  set: "",
  version: "",
  filename,
  ext: filename.includes(".") ? filename.slice(filename.lastIndexOf(".")) : "",
  mime_type:
    media_type === "image" ? "image/png" : media_type === "audio" ? "audio/wav" : "application/octet-stream",
  size_bytes: 2048,
  media_type,
  url: `/api/media/${id}`,
  created_at: "2026-12-30T12:00:00Z",
  ...extra,
});

const png = (name: string) => new File(["x"], name, { type: "image/png" });
const wav = (name: string) => new File(["x"], name, { type: "audio/wav" });

/** jsdom has no ClipboardEvent or DataTransfer. */
function transfer(type: string, key: string, files: File[], text = "") {
  const event = new Event(type, { bubbles: true, cancelable: true });
  Object.defineProperty(event, key, {
    value: { files, types: ["Files"], getData: () => text },
  });
  return event;
}

function makeUndoStack(field: HTMLTextAreaElement, initial: string) {
  let states: string[] = [initial];
  let index = 0;
  field.value = initial;

  const execCommand = vi.fn((command: string, _ui?: boolean, value?: string) => {
    if (command === "undo") {
      if (index === 0) return false;
      index -= 1;
      field.value = states[index];
      return true;
    }
    if (command === "redo") {
      if (index >= states.length - 1) return false;
      index += 1;
      field.value = states[index];
      return true;
    }
    if (command === "insertText" || command === "delete") {
      const insert = command === "insertText" ? (value ?? "") : "";
      const before = field.value.slice(0, field.selectionStart);
      const after = field.value.slice(field.selectionEnd);
      const next = before + insert + after;
      states = states.slice(0, index + 1);
      states.push(next);
      index += 1;
      field.value = next;
      const caret = before.length + insert.length;
      field.setSelectionRange(caret, caret);
      field.dispatchEvent(new Event("input", { bubbles: true }));
      return true;
    }
    return false;
  });

  return {
    execCommand,
    push(next: string) {
      states = states.slice(0, index + 1);
      states.push(next);
      index += 1;
      field.value = next;
    },
    undo() {
      if (index === 0) return false;
      index -= 1;
      field.value = states[index];
      return true;
    },
    redo() {
      if (index >= states.length - 1) return false;
      index += 1;
      field.value = states[index];
      return true;
    },
  };
}

let removeSources: Array<() => void> = [];
let hadExecCommand = false;
let savedExecCommand: unknown;

function registerSource(attachmentIds: number[], seconds = 5.2): PlaybackSource {
  const source: PlaybackSource = {
    attachmentIds,
    position: () => ({ attachmentId: attachmentIds[0], seconds }),
    playFrom: vi.fn(),
    pause: vi.fn(),
  };
  removeSources.push(playback.register(source));
  playback.started(source);
  return source;
}

function setExecCommand(fn: unknown) {
  (document as unknown as Record<string, unknown>).execCommand = fn;
}

beforeEach(() => {
  hadExecCommand = Object.prototype.hasOwnProperty.call(document, "execCommand");
  savedExecCommand = (document as unknown as Record<string, unknown>).execCommand;
  localStorage.clear();
  drafts.reload();
});

afterEach(() => {
  for (const remove of removeSources) remove();
  removeSources = [];
  for (const toast of toasts.items) dismissToast(toast.id);
  localStorage.clear();
  drafts.reload();
  vi.useRealTimers();
  vi.restoreAllMocks();
  if (hadExecCommand) setExecCommand(savedExecCommand);
  else delete (document as unknown as Record<string, unknown>).execCommand;
  delete (window as unknown as Record<string, unknown>).__xss;
  document.body.replaceChildren();
});

describe("Write and Preview tabs", () => {
  it("shows empty state for blank or whitespace-only text", async () => {
    const draft = temporaryDraft("   \n\t  ");
    render(MarkdownEditor, { draft, label: "Body" });

    await fireEvent.click(screen.getByRole("tab", { name: "Preview" }));
    const panel = screen.getByRole("tabpanel", { name: "Preview" });
    expect(within(panel).getByText("Nothing to preview.")).toBeTruthy();

    draft.text = "";
    await tick();
    expect(within(panel).getByText("Nothing to preview.")).toBeTruthy();
  });

  it("renders Markdown and timestamps in Preview, preserves textarea state, and focuses textarea on Write click", async () => {
    const audio = makeAttachment(9, "take.wav", "audio");
    const draft = temporaryDraft("### Heading\n\n**bold** [9@0:05]\n\n- item");
    render(MarkdownEditor, { draft, label: "Body", attachments: [audio] });

    const field = screen.getByLabelText<HTMLTextAreaElement>("Body");
    field.setSelectionRange(4, 11);

    await fireEvent.click(screen.getByRole("tab", { name: "Preview" }));
    const panel = screen.getByRole("tabpanel", { name: "Preview" });
    expect(within(panel).getByRole("heading", { level: 3, name: "Heading" })).toBeTruthy();
    expect(panel.querySelector("strong")?.textContent).toBe("bold");
    expect(within(panel).getByRole("listitem").textContent).toBe("item");
    expect(within(panel).getByRole("button", { name: /0:05/ })).toBeTruthy();
    expect(field.value).toBe("### Heading\n\n**bold** [9@0:05]\n\n- item");
    expect([field.selectionStart, field.selectionEnd]).toEqual([4, 11]);
    expect(field.tabIndex).toBe(-1);

    await fireEvent.click(screen.getByRole("tab", { name: "Write" }), { detail: 1 });
    expect(document.activeElement).toBe(field);
    expect(field.tabIndex).toBe(0);
  });

  it("supports keyboard navigation across the tablist", async () => {
    const draft = temporaryDraft("Hello");
    render(MarkdownEditor, { draft, label: "Body" });

    const tablist = screen.getByRole("tablist", { name: "Write or preview" });
    const writeTab = screen.getByRole("tab", { name: "Write" });
    const previewTab = screen.getByRole("tab", { name: "Preview" });

    writeTab.focus();
    await fireEvent.keyDown(tablist, { key: "ArrowRight" });
    expect(previewTab.getAttribute("aria-selected")).toBe("true");
    expect(document.activeElement).toBe(previewTab);

    await fireEvent.keyDown(tablist, { key: "ArrowLeft" });
    expect(writeTab.getAttribute("aria-selected")).toBe("true");
    expect(document.activeElement).toBe(writeTab);

    await fireEvent.keyDown(tablist, { key: "End" });
    expect(previewTab.getAttribute("aria-selected")).toBe("true");
    expect(document.activeElement).toBe(previewTab);

    await fireEvent.keyDown(tablist, { key: "Home" });
    expect(writeTab.getAttribute("aria-selected")).toBe("true");
    expect(document.activeElement).toBe(writeTab);
  });

  it("neutralizes XSS in Preview and only loads board images", async () => {
    const hostile = [
      "<script>window.__xss=1</script>",
      '<img src=x onerror="window.__xss=1">',
      "[bad](javascript:window.__xss=1)",
      "![ext](https://example.com/a.png)",
      "![ok](/api/media/12)",
    ].join("\n\n");
    const draft = temporaryDraft(hostile);
    render(MarkdownEditor, { draft, label: "Body" });

    await fireEvent.click(screen.getByRole("tab", { name: "Preview" }));
    const panel = screen.getByRole("tabpanel", { name: "Preview" });
    expect(panel.querySelector("script")).toBeNull();

    const imgs = [...panel.querySelectorAll("img")];
    expect(imgs).toHaveLength(1);
    expect(imgs[0].getAttribute("src")).toBe("/api/media/12");

    const extLink = within(panel).getByRole("link", { name: "ext" });
    expect(extLink.getAttribute("href")).toBe("https://example.com/a.png");
    expect(extLink.getAttribute("target")).toBe("_blank");
    expect(extLink.getAttribute("rel")).toBe("noopener noreferrer");

    expect(panel.textContent).toContain("[bad](javascript:window.__xss=1)");
    await new Promise((resolve) => setTimeout(resolve));
    expect((window as unknown as Record<string, unknown>).__xss).toBeUndefined();
  });

  it("renders pending image upload filenames safely in Preview", async () => {
    const send = vi.fn(() => new Promise<Attachment>(() => {}));
    const draft = temporaryDraft("");
    render(MarkdownEditor, { draft, label: "Body", uploads: { send } });

    const field = screen.getByLabelText<HTMLTextAreaElement>("Body");
    await fireEvent(field, transfer("drop", "dataTransfer", [png("a_[1]<x>.png")]));
    await fireEvent.click(screen.getByRole("tab", { name: "Preview" }));

    const panel = screen.getByRole("tabpanel", { name: "Preview" });
    expect(panel.textContent?.trim()).toBe("Uploading a_[1]<x>.png…");
    expect(panel.querySelector("a")).toBeNull();
    expect(panel.querySelector("img")).toBeNull();
  });
});

describe("Toolbar buttons, keyboard shortcuts, and Korean IME", () => {
  it("applies and toggles all toolbar buttons", async () => {
    const draft = temporaryDraft("hello");
    render(MarkdownEditor, { draft, label: "Body" });
    const field = screen.getByLabelText<HTMLTextAreaElement>("Body");
    field.focus();

    const cases: Array<[string, string, string]> = [
      ["Heading", "### hello", "hello"],
      ["Bold", "**hello**", "hello"],
      ["Italic", "_hello_", "hello"],
      ["Quote", "> hello", "hello"],
      ["Code", "`hello`", "hello"],
      ["Bulleted list", "- hello", "hello"],
      ["Numbered list", "1. hello", "hello"],
      ["Task list", "- [ ] hello", "hello"],
    ];

    for (const [name, applied, toggled] of cases) {
      field.value = "hello";
      draft.text = "hello";
      field.setSelectionRange(0, 5);
      await fireEvent.click(screen.getByRole("button", { name }));
      expect(field.value, name).toBe(applied);
      await fireEvent.click(screen.getByRole("button", { name }));
      expect(field.value, `${name} toggle off`).toBe(toggled);
    }

    field.value = "hello";
    draft.text = "hello";
    field.setSelectionRange(0, 5);
    await fireEvent.click(screen.getByRole("button", { name: "Link" }));
    expect(field.value).toBe("[hello](url)");
    expect(field.value.slice(field.selectionStart, field.selectionEnd)).toBe("url");
    await fireEvent.click(screen.getByRole("button", { name: "Link" }));
    expect(field.value).toBe("hello");
  });

  it("handles formatting keyboard shortcuts, modifier guards, and Korean layout", async () => {
    const draft = temporaryDraft("word");
    render(MarkdownEditor, { draft, label: "Body" });
    const field = screen.getByLabelText<HTMLTextAreaElement>("Body");
    field.focus();

    const shortcuts: Array<[KeyboardEventInit, string]> = [
      [{ key: "b", ctrlKey: true }, "**word**"],
      [{ key: "i", ctrlKey: true }, "_word_"],
      [{ key: "e", ctrlKey: true }, "`word`"],
      [{ key: "k", ctrlKey: true }, "[word](url)"],
      [{ key: "b", metaKey: true }, "**word**"],
      [{ key: "ㅠ", code: "KeyB", ctrlKey: true }, "**word**"],
    ];

    for (const [init, expected] of shortcuts) {
      field.value = "word";
      draft.text = "word";
      field.setSelectionRange(0, 4);
      await fireEvent.keyDown(field, init);
      expect(field.value).toBe(expected);
    }

    field.value = "word";
    draft.text = "word";
    field.setSelectionRange(0, 4);
    await fireEvent.keyDown(field, { key: "b", ctrlKey: true, shiftKey: true });
    expect(field.value).toBe("word");
    await fireEvent.keyDown(field, { key: "b", ctrlKey: true, altKey: true });
    expect(field.value).toBe("word");
  });

  it("ignores shortcuts when isComposing is true", async () => {
    const draft = temporaryDraft("word");
    render(MarkdownEditor, { draft, label: "Body" });
    const field = screen.getByLabelText<HTMLTextAreaElement>("Body");
    field.setSelectionRange(0, 4);

    const event = new KeyboardEvent("keydown", {
      key: "b",
      ctrlKey: true,
      isComposing: true,
      bubbles: true,
      cancelable: true,
    });
    await fireEvent(field, event);
    expect(event.defaultPrevented).toBe(false);
    expect(field.value).toBe("word");
  });

  it("guards shortcuts, submit, list continuation, and placeholder swap during composition", async () => {
    vi.useFakeTimers();
    let resolveUpload!: (a: Attachment) => void;
    const send = vi.fn(() => new Promise<Attachment>((resolve) => (resolveUpload = resolve)));
    const onSubmit = vi.fn();
    const draft = temporaryDraft("- item");
    render(MarkdownEditor, { draft, label: "Body", uploads: { send }, onSubmit });

    const field = screen.getByLabelText<HTMLTextAreaElement>("Body");
    field.focus();
    field.setSelectionRange(field.value.length, field.value.length);

    // Drop an image before composing starts so a placeholder sits in the text.
    await fireEvent(field, transfer("drop", "dataTransfer", [png("ime.png")]));
    expect(field.value).toMatch(/!\[Uploading ime\.png…\]\(uploading-\d+\)/);
    const withPlaceholder = field.value;

    await fireEvent.compositionStart(field);

    const boldEvent = new KeyboardEvent("keydown", { key: "b", ctrlKey: true, bubbles: true, cancelable: true });
    await fireEvent(field, boldEvent);
    expect(boldEvent.defaultPrevented).toBe(false);
    expect(field.value).toBe(withPlaceholder);

    const submitEvent = new KeyboardEvent("keydown", {
      key: "Enter",
      ctrlKey: true,
      bubbles: true,
      cancelable: true,
    });
    await fireEvent(field, submitEvent);
    expect(submitEvent.defaultPrevented).toBe(false);
    expect(onSubmit).not.toHaveBeenCalled();

    const breakEvent = new InputEvent("beforeinput", {
      inputType: "insertLineBreak",
      bubbles: true,
      cancelable: true,
    });
    await fireEvent(field, breakEvent);
    expect(breakEvent.defaultPrevented).toBe(false);

    // Upload resolves during composition: swap must be deferred.
    resolveUpload(makeAttachment(201, "ime.png"));
    await vi.advanceTimersByTimeAsync(0);
    await tick();
    expect(field.value).toMatch(/!\[Uploading ime\.png…\]\(uploading-\d+\)/);

    // After compositionend, wait 300ms before swapping.
    await fireEvent.compositionEnd(field);
    await vi.advanceTimersByTimeAsync(299);
    expect(field.value).toMatch(/!\[Uploading ime\.png…\]\(uploading-\d+\)/);

    await vi.advanceTimersByTimeAsync(1);
    expect(field.value).toContain("![ime.png](/api/media/201)");
    expect(field.value).not.toContain("uploading-");
  });
});

describe("MarkdownEditorEdits unit tests", () => {
  it("handles bold, italic, Korean intraword italic, and multiline emphasis", () => {
    expect(toolEdit("bold", { text: "hello", start: 2, end: 2 }).insert).toBe("**hello**");
    expect(toolEdit("bold", { text: "**hello**", start: 2, end: 7 })).toMatchObject({
      from: 0,
      to: 9,
      insert: "hello",
    });
    expect(toolEdit("italic", { text: "***hello***", start: 3, end: 8 })).toMatchObject({
      from: 2,
      to: 9,
      insert: "hello",
    });
    expect(toolEdit("bold", { text: "***hello***", start: 3, end: 8 })).toMatchObject({
      from: 1,
      to: 10,
      insert: "hello",
    });
    // Korean particle follows without a space, so italic uses "*" instead of "_".
    expect(toolEdit("italic", { text: "한글을", start: 0, end: 2 }).insert).toBe("*한글*");
    // Multiline emphasis wraps each list line individually and toggles back off.
    const multi = "- one\n\n- two";
    const applied = toolEdit("bold", { text: multi, start: 0, end: multi.length });
    expect(applied.insert).toBe("- **one**\n\n- **two**");
    expect(toolEdit("bold", { text: applied.insert, start: 0, end: applied.insert.length }).insert).toBe(multi);
  });

  it("handles inline code, backtick escaping, fenced blocks, and unwrapping", () => {
    expect(toolEdit("code", { text: "a`b", start: 0, end: 3 }).insert).toBe("`` a`b ``");
    const wrapped = toolEdit("code", { text: "line1\n```js\nline2", start: 0, end: 17 });
    expect(wrapped.insert).toBe("````\nline1\n```js\nline2\n````");
    expect(toolEdit("code", { text: wrapped.insert, start: 0, end: wrapped.insert.length }).insert).toBe(
      "line1\n```js\nline2",
    );
  });

  it("handles links, URLs, empty cursor, unwrapping, and skips images", () => {
    const word = toolEdit("link", { text: "docs", start: 0, end: 4 });
    expect(word.insert).toBe("[docs](url)");
    expect(word.insert.slice(word.start - word.from, word.end - word.from)).toBe("url");

    const url = toolEdit("link", { text: "https://example.com", start: 0, end: 19 });
    expect(url).toMatchObject({ insert: "[](https://example.com)", start: 1, end: 1 });

    const empty = toolEdit("link", { text: "", start: 0, end: 0 });
    expect(empty).toMatchObject({ insert: "[](url)", start: 1, end: 1 });

    const unwrapped = toolEdit("link", { text: "[docs](https://example.com)", start: 2, end: 4 });
    expect(unwrapped.insert).toBe("docs");

    const image = "![img](/api/media/1)";
    const onImage = toolEdit("link", { text: image, start: 2, end: 5 });
    expect(onImage.insert).toBe("[img](url)");
  });

  it("handles heading, quotes with blank lines, list switching, and enterEdit inside fences", () => {
    expect(toolEdit("heading", { text: "Title", start: 0, end: 5 }).insert).toBe("### Title");
    expect(toolEdit("quote", { text: "a\n\nb", start: 0, end: 4 }).insert).toBe("> a\n> \n> b");
    expect(toolEdit("numbers", { text: "- a\n- b", start: 0, end: 7 }).insert).toBe("1. a\n2. b");
    expect(toolEdit("tasks", { text: "1. a\n2. b", start: 0, end: 9 }).insert).toBe("- [ ] a\n- [ ] b");
    expect(enterEdit({ text: "```\n- item", start: 10, end: 10 })).toBeNull();
  });
});

describe("Enter list continuation", () => {
  it("continues bullet, numbered, and task lists, exits empty items, and respects Shift+Enter", async () => {
    const draft = temporaryDraft("");
    render(MarkdownEditor, { draft, label: "Body" });
    const field = screen.getByLabelText<HTMLTextAreaElement>("Body");
    field.focus();

    const pressEnter = async (text: string, expected: string) => {
      field.value = text;
      draft.text = text;
      field.setSelectionRange(text.length, text.length);
      const event = new InputEvent("beforeinput", {
        inputType: "insertLineBreak",
        bubbles: true,
        cancelable: true,
      });
      await fireEvent(field, event);
      expect(event.defaultPrevented).toBe(true);
      expect(field.value).toBe(expected);
    };

    await pressEnter("- one", "- one\n- ");
    await pressEnter("1. one", "1. one\n2. ");
    await pressEnter("- [x] done", "- [x] done\n- [ ] ");
    await pressEnter("- one\n- ", "- one\n\n");

    field.value = "- one";
    draft.text = "- one";
    field.setSelectionRange(5, 5);
    await fireEvent.keyDown(field, { key: "Enter", shiftKey: true });
    const shifted = new InputEvent("beforeinput", {
      inputType: "insertLineBreak",
      bubbles: true,
      cancelable: true,
    });
    await fireEvent(field, shifted);
    expect(shifted.defaultPrevented).toBe(false);
    expect(field.value).toBe("- one");
  });
});

describe("Pasted and dropped files", () => {
  it("pastes a screenshot with a generated name, swaps placeholder in place, and hides inline image from file list", async () => {
    let finish!: (a: Attachment) => void;
    const send = vi.fn(() => new Promise<Attachment>((resolve) => (finish = resolve)));
    const draft = temporaryDraft("before  after");
    render(MarkdownEditor, { draft, label: "Body", uploads: { send } });

    const field = screen.getByLabelText<HTMLTextAreaElement>("Body");
    field.setSelectionRange(7, 7);
    const paste = transfer("paste", "clipboardData", [png("image.png")]);
    await fireEvent(field, paste);

    expect(paste.defaultPrevented).toBe(true);
    const uploadedFile = (send.mock.calls[0] as unknown as [File])[0];
    expect(uploadedFile.name).toMatch(/^screenshot-\d{4}-\d\d-\d\d-\d{6}\.png$/);
    expect(field.value).toMatch(
      /^before !\[Uploading screenshot-\d{4}-\d\d-\d\d-\d{6}\.png…\]\(uploading-\d+\) after$/,
    );
    expect(screen.getByText("Uploading…")).toBeTruthy();

    finish(makeAttachment(301, uploadedFile.name));
    await waitFor(() =>
      expect(field.value).toBe(`before ![${uploadedFile.name}](/api/media/301) after`),
    );
    expect(field.selectionStart).toBe(`before ![${uploadedFile.name}](/api/media/301)`.length);
    expect(screen.queryByRole("link", { name: uploadedFile.name })).toBeNull();
  });

  it("re-lists an inline image in the file list if removed or wrapped in inline code", async () => {
    const send = vi.fn(async () => makeAttachment(302, "shot.png"));
    const draft = temporaryDraft("");
    render(MarkdownEditor, { draft, label: "Body", uploads: { send } });

    const field = screen.getByLabelText<HTMLTextAreaElement>("Body");
    await fireEvent(field, transfer("drop", "dataTransfer", [png("shot.png")]));
    await waitFor(() => expect(field.value).toBe("![shot.png](/api/media/302)\n"));
    expect(screen.queryByRole("link", { name: "shot.png" })).toBeNull();

    await fireEvent.input(field, { target: { value: "`![shot.png](/api/media/302)`" } });
    expect(await screen.findByRole("link", { name: "shot.png" })).toBeTruthy();

    await fireEvent.input(field, { target: { value: "![shot.png](/api/media/302)" } });
    await waitFor(() => expect(screen.queryByRole("link", { name: "shot.png" })).toBeNull());

    await fireEvent.input(field, { target: { value: "removed" } });
    expect(await screen.findByRole("link", { name: "shot.png" })).toBeTruthy();
  });

  it("lists images from Choose files and dropped non-images without inserting markdown", async () => {
    const send = vi.fn(async (file: File) =>
      file.name.endsWith(".wav") ? makeAttachment(303, file.name, "audio") : makeAttachment(304, file.name),
    );
    const draft = temporaryDraft("");
    render(MarkdownEditor, { draft, label: "Body", uploads: { send } });

    const field = screen.getByLabelText<HTMLTextAreaElement>("Body");
    await fireEvent.change(screen.getByLabelText("Choose files"), { target: { files: [png("chosen.png")] } });
    await fireEvent(field, transfer("drop", "dataTransfer", [wav("take.wav")]));

    expect(await screen.findByRole("link", { name: "chosen.png" })).toBeTruthy();
    expect(await screen.findByRole("link", { name: "take.wav" })).toBeTruthy();
    expect(field.value).toBe("");
  });

  it("removes placeholder on failure, retries cleanly, and aborts on cancel", async () => {
    const send = vi
      .fn<(file: File, signal: AbortSignal) => Promise<Attachment>>()
      .mockRejectedValueOnce(new ApiError(0, "Can't reach the board."));
    const draft = temporaryDraft("");
    render(MarkdownEditor, { draft, label: "Body", uploads: { send } });

    const field = screen.getByLabelText<HTMLTextAreaElement>("Body");
    await fireEvent(field, transfer("drop", "dataTransfer", [png("retry.png")]));
    await screen.findByText("Can't reach the board.");
    expect(field.value).toBe("");

    send.mockResolvedValueOnce(makeAttachment(305, "retry.png"));
    await fireEvent.click(screen.getByRole("button", { name: "Retry retry.png" }));
    await waitFor(() => expect(field.value).toBe("![retry.png](/api/media/305)\n"));

    send.mockReturnValueOnce(new Promise(() => {}));
    await fireEvent(field, transfer("drop", "dataTransfer", [png("cancel.png")]));
    expect(field.value).toMatch(/!\[Uploading cancel\.png…\]\(uploading-\d+\)/);
    await fireEvent.click(screen.getByRole("button", { name: "Remove cancel.png" }));
    expect(send.mock.calls[2][1].aborted).toBe(true);
    expect(field.value).toBe("![retry.png](/api/media/305)\n");
  });

  it("keeps Preview open when dropping an image and swaps to an img tag when complete", async () => {
    let finish!: (a: Attachment) => void;
    const send = vi.fn(() => new Promise<Attachment>((resolve) => (finish = resolve)));
    const draft = temporaryDraft("");
    render(MarkdownEditor, { draft, label: "Body", uploads: { send } });

    await fireEvent.click(screen.getByRole("tab", { name: "Preview" }));
    const field = screen.getByLabelText<HTMLTextAreaElement>("Body");
    await fireEvent(field, transfer("drop", "dataTransfer", [png("shot.png")]));

    const panel = screen.getByRole("tabpanel", { name: "Preview" });
    expect(panel.textContent).toContain("Uploading shot.png…");

    finish(makeAttachment(306, "shot.png"));
    await waitFor(() => {
      const img = panel.querySelector("img");
      expect(img?.getAttribute("src")).toBe("/api/media/306");
    });
    expect(screen.getByRole("tab", { name: "Preview" }).getAttribute("aria-selected")).toBe("true");
  });

  it("refuses pasted and dropped files with a toast when uploads prop is omitted", async () => {
    const draft = temporaryDraft("");
    render(MarkdownEditor, { draft, label: "Body" });
    const field = screen.getByLabelText<HTMLTextAreaElement>("Body");

    const paste = transfer("paste", "clipboardData", [png("shot.png")]);
    await fireEvent(field, paste);
    expect(paste.defaultPrevented).toBe(true);

    const drop = transfer("drop", "dataTransfer", [png("shot.png")]);
    await fireEvent(field, drop);
    expect(drop.defaultPrevented).toBe(true);

    expect(toasts.items.map((t) => t.text)).toEqual([
      "Files can't be added here. Add them to a comment instead.",
      "Files can't be added here. Add them to a comment instead.",
    ]);
  });
});

describe("Undo and redo past placeholder swaps", () => {
  it("steps past a stale placeholder for a successful upload", async () => {
    vi.useFakeTimers();
    const field = document.createElement("textarea");
    document.body.append(field);
    field.focus();

    const mark = "![Uploading a.png…](uploading-1)";
    const pic = "![a.png](/api/media/1)";
    const history = makeUndoStack(field, "before\n");
    history.push(`before\n${mark}\n`);
    history.push(`before\n${pic}\n`);
    setExecCommand(history.execCommand);

    history.undo();
    expect(field.value).toBe(`before\n${mark}\n`);
    undoPast(field, new Map([[mark, pic]]));
    await vi.advanceTimersByTimeAsync(0);
    expect(field.value).toBe("before\n");
  });

  it("steps past a stale placeholder for a failed or cancelled upload (empty picture)", async () => {
    vi.useFakeTimers();
    const field = document.createElement("textarea");
    document.body.append(field);
    field.focus();

    const mark = "![Uploading fail.png…](uploading-2)";
    const history = makeUndoStack(field, "before\n");
    history.push(`before\n${mark}\n`);
    history.push("before\n");
    setExecCommand(history.execCommand);

    history.undo();
    expect(field.value).toBe(`before\n${mark}\n`);
    undoPast(field, new Map([[mark, ""]]));
    await vi.advanceTimersByTimeAsync(0);
    expect(field.value).toBe("before\n");
  });

  it("rolls back undo when user text was typed between placeholder and completion", async () => {
    vi.useFakeTimers();
    const field = document.createElement("textarea");
    document.body.append(field);
    field.focus();

    const mark = "![Uploading a.png…](uploading-3)";
    const pic = "![a.png](/api/media/3)";
    const history = makeUndoStack(field, "before");
    history.push(`before ${mark} typed`);
    history.push(`before ${pic} typed`);
    setExecCommand(history.execCommand);

    history.undo();
    undoPast(field, new Map([[mark, pic]]));
    await vi.advanceTimersByTimeAsync(0);
    expect(field.value).toBe(`before ${mark} typed`);
  });

  it("steps forward past a stale placeholder on redo", async () => {
    vi.useFakeTimers();
    const field = document.createElement("textarea");
    document.body.append(field);
    field.focus();

    const mark = "![Uploading a.png…](uploading-4)";
    const pic = "![a.png](/api/media/4)";
    const history = makeUndoStack(field, "before");
    history.push(`before\n${mark}`);
    history.push(`before\n${pic}`);
    setExecCommand(history.execCommand);

    history.undo();
    history.undo();
    expect(field.value).toBe("before");

    history.redo();
    expect(field.value).toBe(`before\n${mark}`);
    redoPast(field, new Map([[mark, pic]]));
    await vi.advanceTimersByTimeAsync(0);
    expect(field.value).toBe(`before\n${pic}`);
  });

  it("integrates historyUndo and historyRedo input events in MarkdownEditor", async () => {
    vi.useFakeTimers();
    let finish!: (a: Attachment) => void;
    const send = vi.fn(() => new Promise<Attachment>((resolve) => (finish = resolve)));
    const draft = temporaryDraft("intro");
    render(MarkdownEditor, { draft, label: "Body", uploads: { send } });

    const field = screen.getByLabelText<HTMLTextAreaElement>("Body");
    field.focus();
    const history = makeUndoStack(field, "intro");
    setExecCommand(history.execCommand);

    field.setSelectionRange(5, 5);
    await fireEvent(field, transfer("drop", "dataTransfer", [png("pic.png")]));
    expect(field.value).toMatch(/^intro!\[Uploading pic\.png…\]\(uploading-\d+\)$/);

    finish(makeAttachment(401, "pic.png"));
    await vi.advanceTimersByTimeAsync(0);
    await tick();
    expect(field.value).toBe("intro![pic.png](/api/media/401)");

    history.undo();
    expect(field.value).toMatch(/uploading-\d+/);
    await fireEvent(field, new InputEvent("input", { inputType: "historyUndo", bubbles: true }));
    await vi.advanceTimersByTimeAsync(0);
    expect(field.value).toBe("intro");

    history.redo();
    expect(field.value).toMatch(/uploading-\d+/);
    await fireEvent(field, new InputEvent("input", { inputType: "historyRedo", bubbles: true }));
    await vi.advanceTimersByTimeAsync(0);
    expect(field.value).toBe("intro![pic.png](/api/media/401)");
  });
});

describe("T timestamp insertion via playback", () => {
  it("inserts timestamps at cursor with surrounding spaces and works while in Preview", async () => {
    const audio = makeAttachment(9, "take.wav", "audio");
    const draft = temporaryDraft("Here it clicks");
    render(MarkdownEditor, { draft, label: "Body", attachments: [audio] });
    const field = screen.getByLabelText<HTMLTextAreaElement>("Body");
    field.setSelectionRange(4, 4);

    registerSource([9], 5.2);
    await fireEvent.keyDown(document, { key: "t" });
    expect(field.value).toBe("Here [9@0:05.2] it clicks");

    await fireEvent.click(screen.getByRole("tab", { name: "Preview" }));
    await fireEvent.keyDown(document, { key: "t" });
    expect(screen.getByRole("tab", { name: "Preview" }).getAttribute("aria-selected")).toBe("true");
    const panel = screen.getByRole("tabpanel", { name: "Preview" });
    expect(within(panel).getAllByRole("button", { name: /0:05\.2/ })).toHaveLength(2);
  });

  it("targets the most recently focused editor and falls back when unmounted", async () => {
    const firstDraft = temporaryDraft("one");
    const secondDraft = temporaryDraft("two");
    render(MarkdownEditor, { draft: firstDraft, label: "First" });
    const second = render(MarkdownEditor, { draft: secondDraft, label: "Second" });

    const firstField = screen.getByLabelText<HTMLTextAreaElement>("First");
    const secondField = screen.getByLabelText<HTMLTextAreaElement>("Second");
    firstField.setSelectionRange(3, 3);
    secondField.setSelectionRange(3, 3);

    registerSource([9], 1.5);
    secondField.focus();
    await fireEvent.keyDown(document, { key: "t" });
    expect(secondField.value).toBe("two [9@0:01.5] ");
    expect(firstField.value).toBe("one");

    second.unmount();
    await fireEvent.keyDown(document, { key: "t" });
    expect(firstField.value).toBe("one [9@0:01.5] ");
  });
});

describe("Ctrl+Enter submission and IssueDetailField edit mode", () => {
  it("calls onSubmit on Ctrl+Enter and Meta+Enter from textarea, tabs, and preview panel, but not from file buttons", async () => {
    const onSubmit = vi.fn();
    const draft = temporaryDraft("hello");
    const send = vi.fn(async () => makeAttachment(501, "a.png"));
    render(MarkdownEditor, { draft, label: "Body", uploads: { send }, onSubmit });

    const field = screen.getByLabelText<HTMLTextAreaElement>("Body");
    const writeTab = screen.getByRole("tab", { name: "Write" });
    const previewTab = screen.getByRole("tab", { name: "Preview" });

    await fireEvent.keyDown(field, { key: "Enter", ctrlKey: true });
    await fireEvent.keyDown(field, { key: "Enter", metaKey: true });
    await fireEvent.keyDown(writeTab, { key: "Enter", ctrlKey: true });
    await fireEvent.keyDown(previewTab, { key: "Enter", ctrlKey: true });
    expect(onSubmit).toHaveBeenCalledTimes(4);

    await fireEvent.click(previewTab);
    await fireEvent.keyDown(screen.getByRole("tabpanel", { name: "Preview" }), { key: "Enter", ctrlKey: true });
    expect(onSubmit).toHaveBeenCalledTimes(5);

    await fireEvent.keyDown(screen.getByRole("button", { name: "Add files" }), { key: "Enter", ctrlKey: true });
    expect(onSubmit).toHaveBeenCalledTimes(5);
  });

  it("does not prevent default on Ctrl+Enter when onSubmit is omitted", async () => {
    const parentKeyDown = vi.fn();
    const draft = temporaryDraft("hello");
    render(MarkdownEditor, { draft, label: "Body" });
    document.addEventListener("keydown", parentKeyDown);

    try {
      const event = new KeyboardEvent("keydown", {
        key: "Enter",
        ctrlKey: true,
        bubbles: true,
        cancelable: true,
      });
      await fireEvent(screen.getByLabelText("Body"), event);
      expect(event.defaultPrevented).toBe(false);
      expect(parentKeyDown).toHaveBeenCalledOnce();
    } finally {
      document.removeEventListener("keydown", parentKeyDown);
    }
  });

  it("saves IssueDetailField multiline edits on Ctrl+Enter from textarea and Preview tab", async () => {
    const save = vi.fn(async () => {});
    const children = createRawSnippet(() => ({ render: () => "<p>Initial</p>" }));
    render(IssueDetailField, {
      name: "description",
      value: "Initial",
      multiline: true,
      save,
      children,
    });

    await fireEvent.click(screen.getByRole("button", { name: "Edit description" }));
    const field = screen.getByLabelText<HTMLTextAreaElement>("New description");
    await fireEvent.input(field, { target: { value: "Updated 1" } });
    await fireEvent.keyDown(field, { key: "Enter", ctrlKey: true });
    await waitFor(() => expect(save).toHaveBeenCalledWith("Updated 1"));

    await fireEvent.click(screen.getByRole("button", { name: "Edit description" }));
    const field2 = screen.getByLabelText<HTMLTextAreaElement>("New description");
    await fireEvent.input(field2, { target: { value: "**Updated 2**" } });
    const previewTab = screen.getByRole("tab", { name: "Preview" });
    await fireEvent.click(previewTab);
    expect(screen.getByRole("tabpanel", { name: "Preview" }).querySelector("strong")?.textContent).toBe("Updated 2");
    await fireEvent.keyDown(previewTab, { key: "Enter", ctrlKey: true });
    await waitFor(() => expect(save).toHaveBeenCalledWith("**Updated 2**"));
  });
});

describe("Draft preservation across remounts and background uploads", () => {
  it("restores unposted text after unmount and reload", async () => {
    const store = new DraftStore(localStorage);
    const first = render(MarkdownEditor, { draft: store.comment(42), label: "Body" });
    await fireEvent.input(screen.getByLabelText("Body"), { target: { value: "Saved text" } });
    first.unmount();

    store.reload();
    render(MarkdownEditor, { draft: store.comment(42), label: "Body" });
    expect(screen.getByLabelText<HTMLTextAreaElement>("Body").value).toBe("Saved text");
  });

  it("swaps placeholders for uploads that finished while unmounted and stores settled text", async () => {
    let finish!: (a: Attachment) => void;
    const send = vi.fn(() => new Promise<Attachment>((resolve) => (finish = resolve)));
    const draft = drafts.comment(43);
    const first = render(MarkdownEditor, { draft, label: "Body", uploads: { send } });

    const field = screen.getByLabelText<HTMLTextAreaElement>("Body");
    await fireEvent(field, transfer("drop", "dataTransfer", [png("bg.png")]));
    expect(field.value).toMatch(/!\[Uploading bg\.png…\]\(uploading-\d+\)/);
    first.unmount();

    finish(makeAttachment(601, "bg.png"));
    await Promise.resolve();
    await Promise.resolve();

    render(MarkdownEditor, { draft: drafts.comment(43), label: "Body", uploads: { send } });
    const remounted = screen.getByLabelText<HTMLTextAreaElement>("Body");
    expect(remounted.value).toBe("![bg.png](/api/media/601)\n");

    const raw = localStorage.getItem(draft.key);
    expect(raw).not.toBeNull();
    expect(raw).toContain("![bg.png](/api/media/601)");
    expect(raw).not.toContain("uploading-");
  });
});

it("links #42 in the preview to its project, and leaves it as text without one", async () => {
  vi.stubGlobal("fetch", async () => Response.json([]));
  try {
    const draft = temporaryDraft("See #42");
    const view = render(MarkdownEditor, { draft, label: "Body", projectId: 7, projectSlug: "piano" });
    await fireEvent.click(screen.getByRole("tab", { name: "Preview" }));
    expect(screen.getByRole("link", { name: "#42" }).getAttribute("href")).toBe("#/issues/piano/42");
    await view.rerender({ projectId: undefined, projectSlug: undefined });
    expect(screen.queryByRole("link")).toBeNull();
    expect(screen.getByRole("tabpanel", { name: "Preview" }).textContent).toContain("See #42");
  } finally {
    vi.unstubAllGlobals();
  }
});
