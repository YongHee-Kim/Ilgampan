import { fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { getRefs } from "../lib/api";
import { temporaryDraft } from "../lib/drafts.svelte";
import { clearRefs } from "../lib/refs.svelte";
import type { IssueRef } from "../lib/types";
import { findRefTrigger } from "./IssueRefSuggest.svelte";
import MarkdownEditor from "./MarkdownEditor.svelte";

vi.mock("../lib/api", async (original) => ({
  ...(await original<typeof import("../lib/api")>()),
  getRefs: vi.fn(),
}));

const mockedGetRefs = vi.mocked(getRefs);

/** The id differs from the number, so that a mix-up shows. */
const makeRef = (number: number, extra: Partial<IssueRef> = {}): IssueRef => ({
  id: 1000 + number,
  number,
  project_id: 7,
  title: `Issue ${number}`,
  status: "open",
  project_slug: "board",
  labels: [],
  author: "human",
  agent_name: "",
  created_at: "2026-12-30T10:00:00Z",
  excerpt: "",
  ...extra,
});

beforeEach(() => {
  vi.resetAllMocks();
  clearRefs();
  mockedGetRefs.mockResolvedValue([]);
});

afterEach(() => {
  clearRefs();
  vi.useRealTimers();
});

describe("findRefTrigger", () => {
  it("matches bare # and #query at start or after whitespace/punctuation", () => {
    expect(findRefTrigger("#", 1, 1)).toEqual({ from: 0, to: 1, query: "" });
    expect(findRefTrigger("See #42", 7, 7)).toEqual({ from: 4, to: 7, query: "42" });
    expect(findRefTrigger("(#ref", 5, 5)).toEqual({ from: 1, to: 5, query: "ref" });
    expect(findRefTrigger("line1\n- #버그", 11, 11)).toEqual({ from: 8, to: 11, query: "버그" });
  });

  it("does not trigger inside words, headings, spaces, selections, or code", () => {
    expect(findRefTrigger("C#4", 3, 3)).toBeNull();
    expect(findRefTrigger("foo#bar", 7, 7)).toBeNull();
    expect(findRefTrigger("##", 2, 2)).toBeNull();
    expect(findRefTrigger("# Heading", 9, 9)).toBeNull();
    expect(findRefTrigger("See #42 ", 8, 8)).toBeNull();
    expect(findRefTrigger("See #42", 4, 7)).toBeNull();
    expect(findRefTrigger("`#42", 4, 4)).toBeNull();
    expect(findRefTrigger("```\n#42", 7, 7)).toBeNull();
  });
});

describe("IssueRefSuggest in MarkdownEditor", () => {
  it("debounces searchRefs, displays results, and supports ArrowDown/ArrowUp/Enter/Tab/Escape", async () => {
    vi.useFakeTimers();
    const results = [
      makeRef(14, { title: "Issue references", status: "in_progress", project_slug: "board" }),
      makeRef(15, { title: "New issue page", status: "open", project_slug: "board" }),
    ];
    mockedGetRefs.mockResolvedValue(results);

    const onCursor = vi.fn();
    const onKey = vi.fn();
    const draft = temporaryDraft("");
    render(MarkdownEditor, { draft, label: "Body", projectId: 7, onCursor, onKey });

    const field = screen.getByLabelText<HTMLTextAreaElement>("Body");
    field.focus();

    await fireEvent.input(field, { target: { value: "See #1" } });
    field.setSelectionRange(6, 6);
    await fireEvent.input(field, { target: { value: "See #1" } });

    expect(onCursor).toHaveBeenCalled();
    expect(mockedGetRefs).not.toHaveBeenCalled();

    await vi.advanceTimersByTimeAsync(150);
    expect(mockedGetRefs).toHaveBeenCalledExactlyOnceWith({ q: "1", project_id: 7 }, expect.any(AbortSignal));

    const listbox = await screen.findByRole("listbox", { name: "Issue suggestions" });
    const options = screen.getAllByRole("option");
    expect(listbox).toBeTruthy();
    expect(options).toHaveLength(2);
    expect(options[0].textContent).toContain("#14");
    expect(options[0].textContent).toContain("In progress");
    expect(options[0].textContent).toContain("Issue references");
    expect(options[0].textContent).toContain("board");
    expect(options[0].getAttribute("aria-selected")).toBe("true");

    // ArrowDown selects second option, ArrowUp returns to first, ArrowDown selects second again.
    await fireEvent.keyDown(field, { key: "ArrowDown" });
    expect(options[1].getAttribute("aria-selected")).toBe("true");
    await fireEvent.keyDown(field, { key: "ArrowUp" });
    expect(options[0].getAttribute("aria-selected")).toBe("true");
    await fireEvent.keyDown(field, { key: "ArrowDown" });
    expect(options[1].getAttribute("aria-selected")).toBe("true");

    // Enter inserts #15 and dismisses suggestions without firing caller onKey.
    onKey.mockClear();
    await fireEvent.keyDown(field, { key: "Enter" });
    expect(field.value).toBe("See #15");
    expect(screen.queryByRole("listbox")).toBeNull();
    expect(onKey).not.toHaveBeenCalled();

    // Typing another trigger and using Tab inserts the active item.
    field.value = "See #15 and #1";
    field.setSelectionRange(14, 14);
    await fireEvent.input(field, { target: { value: "See #15 and #1" } });
    await vi.advanceTimersByTimeAsync(150);
    expect(await screen.findByRole("listbox")).toBeTruthy();

    await fireEvent.keyDown(field, { key: "Tab" });
    expect(field.value).toBe("See #15 and #14");
    expect(screen.queryByRole("listbox")).toBeNull();

    // Escape dismisses without modifying text.
    field.value = "Also #1";
    field.setSelectionRange(7, 7);
    await fireEvent.input(field, { target: { value: "Also #1" } });
    await vi.advanceTimersByTimeAsync(150);
    expect(await screen.findByRole("listbox")).toBeTruthy();

    await fireEvent.keyDown(field, { key: "Escape" });
    expect(screen.queryByRole("listbox")).toBeNull();
    expect(field.value).toBe("Also #1");

    // When closed, caller onKey still receives keys.
    await fireEvent.keyDown(field, { key: "a" });
    expect(onKey).toHaveBeenCalled();
  });

  it("does not trigger while Korean IME composing is active", async () => {
    vi.useFakeTimers();
    mockedGetRefs.mockResolvedValue([makeRef(14)]);

    const draft = temporaryDraft("");
    render(MarkdownEditor, { draft, label: "Body", projectId: 7 });
    const field = screen.getByLabelText<HTMLTextAreaElement>("Body");
    field.focus();

    await fireEvent.compositionStart(field);
    field.value = "#한";
    field.setSelectionRange(2, 2);
    await fireEvent.input(field, { target: { value: "#한" } });
    await vi.advanceTimersByTimeAsync(200);

    expect(mockedGetRefs).not.toHaveBeenCalled();
    expect(screen.queryByRole("listbox")).toBeNull();

    // Once composition ends, suggestions fetch normally.
    await fireEvent.compositionEnd(field);
    await vi.advanceTimersByTimeAsync(150);
    await waitFor(() => expect(mockedGetRefs).toHaveBeenCalledWith({ q: "한", project_id: 7 }, expect.any(AbortSignal)));
  });

  it("suggests nothing without a project, because #42 would mean nothing there", async () => {
    vi.useFakeTimers();
    mockedGetRefs.mockResolvedValue([makeRef(14)]);
    const view = render(MarkdownEditor, { draft: temporaryDraft(""), label: "Body" });
    const field = screen.getByLabelText<HTMLTextAreaElement>("Body");
    field.focus();
    const type = async (value: string) => {
      field.value = value;
      field.setSelectionRange(value.length, value.length);
      await fireEvent.input(field, { target: { value } });
      await vi.advanceTimersByTimeAsync(200);
    };
    await type("#1");
    expect(mockedGetRefs).not.toHaveBeenCalled();
    expect(screen.queryByRole("listbox")).toBeNull();

    await view.rerender({ projectId: 7 });
    await type("#14");
    expect(mockedGetRefs).toHaveBeenCalledExactlyOnceWith({ q: "14", project_id: 7 }, expect.any(AbortSignal));
    expect(screen.getByRole("option").textContent).toContain("#14");
  });
});
