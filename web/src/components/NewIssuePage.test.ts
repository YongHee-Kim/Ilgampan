import { fireEvent, render, screen, waitFor, within } from "@testing-library/svelte";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ApiError, createIssue, listLabels } from "../lib/api";
import { newIssueDraft, rewriteUploadRefs } from "../lib/new-issue-draft.svelte";
import type { IssueDetail, Label, Project } from "../lib/types";
import NewIssuePage from "./NewIssuePage.svelte";

vi.mock("../lib/api", async (original) => ({
  ...(await original<typeof import("../lib/api")>()),
  createIssue: vi.fn(),
  getRefs: vi.fn(async () => []),
  listLabels: vi.fn(),
}));

const mockedCreateIssue = vi.mocked(createIssue);
const mockedListLabels = vi.mocked(listLabels);

const makeProject = (id: number, slug: string, name: string): Project => ({
  id,
  slug,
  name,
  repo_tag: "",
  created_at: "2026-12-30T10:00:00Z",
  counts: { open: 0, in_progress: 0, blocked: 0, review: 0, closed: 0 },
});

const makeLabel = (id: number, project_id: number, name: string, colour = "#d73a4a"): Label => ({
  id,
  project_id,
  name,
  colour,
  description: `${name} label`,
  issue_count: 0,
});

const projects = [makeProject(1, "piano", "Piano"), makeProject(2, "board", "Board")];
const labelsByProject: Record<number, Label[]> = {
  1: [makeLabel(101, 1, "bug"), makeLabel(102, 1, "audio", "#0075ca")],
  2: [makeLabel(201, 2, "bug"), makeLabel(202, 2, "ui", "#7057ff")],
};

const png = (name: string) => new File(["png-bytes"], name, { type: "image/png" });
const wav = (name: string) => new File(["wav-bytes"], name, { type: "audio/wav" });

function transfer(type: string, key: string, files: File[]) {
  const event = new Event(type, { bubbles: true, cancelable: true });
  Object.defineProperty(event, key, { value: { files, types: ["Files"], getData: () => "" } });
  return event;
}

let blobCounter = 0;
const createObjectURL = vi.fn();
const revokeObjectURL = vi.fn();

beforeEach(() => {
  vi.resetAllMocks();
  blobCounter = 0;
  createObjectURL.mockImplementation(() => `blob:http://localhost/staged-${++blobCounter}`);
  localStorage.clear();
  newIssueDraft.reload();
  mockedListLabels.mockImplementation(async (pid) => labelsByProject[pid] ?? []);
  mockedCreateIssue.mockResolvedValue({ id: 99, title: "Created" } as IssueDetail);
  vi.stubGlobal("URL", Object.assign(URL, { createObjectURL, revokeObjectURL }));
});

afterEach(() => {
  localStorage.clear();
  newIssueDraft.reload();
  vi.restoreAllMocks();
});

describe("rewriteUploadRefs", () => {
  it("re-indexes upload:N addresses in links and images while ignoring code", () => {
    const text = [
      "![second](upload:2)",
      "[audio](upload:3)",
      "`![code](upload:2)`",
      "```\n![block](upload:2)\n```",
      "![removed](upload:1)",
    ].join("\n\n");
    const rewritten = rewriteUploadRefs(
      text,
      new Map([
        [2, 1],
        [3, 2],
      ]),
      new Set([1]),
    );
    expect(rewritten).toContain("![second](upload:1)");
    expect(rewritten).toContain("[audio](upload:2)");
    expect(rewritten).toContain("`![code](upload:2)`");
    expect(rewritten).toContain("```\n![block](upload:2)\n```");
    expect(rewritten).toContain("![removed]()");
  });
});

describe("NewIssuePage", () => {
  it("initializes project, defaults assignee to GPT, reloads/prunes labels, and creates an issue", async () => {
    const onCreated = vi.fn();
    const onCancel = vi.fn();
    render(NewIssuePage, { projects, initialProjectId: 1, onCreated, onCancel });

    const projectSelect = screen.getByLabelText<HTMLSelectElement>("Project");
    const assigneeSelect = screen.getByLabelText<HTMLSelectElement>("Assignee");
    expect(projectSelect.value).toBe("1");
    expect(assigneeSelect.value).toBe("agent");

    // Pick both "bug" and "audio" on project 1.
    await fireEvent.click(await screen.findByLabelText("bug"));
    await fireEvent.click(screen.getByLabelText("audio"));

    // Switch to project 2: "bug" stays, "audio" is pruned.
    await fireEvent.change(projectSelect, { target: { value: "2" } });
    await screen.findByLabelText("ui");
    expect(screen.getByLabelText<HTMLInputElement>("bug").checked).toBe(true);
    expect(screen.queryByLabelText("audio")).toBeNull();

    await fireEvent.input(screen.getByLabelText("Title"), { target: { value: "Add hover cards" } });
    await fireEvent.input(screen.getByLabelText("Description"), { target: { value: "See #14" } });
    await fireEvent.change(assigneeSelect, { target: { value: "human" } });
    await fireEvent.input(screen.getByLabelText("Branch or commit"), { target: { value: "main" } });

    await fireEvent.click(screen.getByRole("button", { name: "Create issue" }));

    await waitFor(() => expect(onCreated).toHaveBeenCalledWith({ id: 99, title: "Created" }));
    expect(mockedCreateIssue).toHaveBeenCalledWith(
      {
        project_id: 2,
        title: "Add hover cards",
        body: "See #14",
        labels: ["bug"],
        assignee: "human",
        repo_ref: "main",
      },
      [],
    );
    // Draft is cleared after successful submit.
    expect(localStorage.getItem("ilgampan.new-issue.v1")).toBeNull();
  });

  it("links #14 in the preview to the chosen project", async () => {
    render(NewIssuePage, { projects, onCreated: vi.fn(), onCancel: vi.fn() });
    await fireEvent.input(screen.getByLabelText("Description"), { target: { value: "See #14" } });
    await fireEvent.click(screen.getByRole("tab", { name: "Preview" }));
    expect(screen.queryByRole("link", { name: "#14" })).toBeNull();
    for (const [id, slug] of [["1", "piano"], ["2", "board"]]) {
      await fireEvent.change(screen.getByLabelText("Project"), { target: { value: id } });
      expect(screen.getByRole("link", { name: "#14" }).getAttribute("href")).toBe(`#/issues/${slug}/14`);
    }
  });

  it("stages local files, previews staged images, re-indexes upload:N after removal, and revokes URLs", async () => {
    const onCreated = vi.fn();
    const { unmount } = render(NewIssuePage, { projects: [projects[0]], onCreated, onCancel: vi.fn() });

    const body = screen.getByLabelText<HTMLTextAreaElement>("Description");
    const fileA = png("first.png");
    const fileB = wav("clip.wav");
    const fileC = png("second.png");

    // Stage 3 files: 1=first.png (inline), 2=clip.wav (listed), 3=second.png (inline).
    await fireEvent(body, transfer("drop", "dataTransfer", [fileA]));
    await waitFor(() => expect(body.value).toContain("![first.png](upload:1)"));

    await fireEvent(body, transfer("drop", "dataTransfer", [fileB]));
    await screen.findByRole("link", { name: "clip.wav" });

    body.setSelectionRange(body.value.length, body.value.length);
    await fireEvent(body, transfer("drop", "dataTransfer", [fileC]));
    await waitFor(() => expect(body.value).toContain("![second.png](upload:3)"));

    // Preview shows staged images via blob object URLs.
    await fireEvent.click(screen.getByRole("tab", { name: "Preview" }));
    const preview = screen.getByRole("tabpanel", { name: "Preview" });
    const imgs = [...preview.querySelectorAll("img")];
    expect(imgs.map((img) => img.getAttribute("src"))).toEqual([
      "blob:http://localhost/staged-1",
      "blob:http://localhost/staged-3",
    ]);
    await fireEvent.click(screen.getByRole("tab", { name: "Write" }));

    // Remove first.png from text so it appears in the file list, then remove both first.png and clip.wav.
    await fireEvent.input(body, { target: { value: "Keep this:\n![second.png](upload:3)" } });
    await screen.findByRole("link", { name: "first.png" });
    await fireEvent.click(screen.getByRole("button", { name: "Remove first.png" }));
    await fireEvent.click(screen.getByRole("button", { name: "Remove clip.wav" }));

    await waitFor(() => {
      expect(revokeObjectURL).toHaveBeenCalledWith("blob:http://localhost/staged-1");
      expect(revokeObjectURL).toHaveBeenCalledWith("blob:http://localhost/staged-2");
    });

    await fireEvent.input(screen.getByLabelText("Title"), { target: { value: "With screenshot" } });
    await fireEvent.click(screen.getByRole("button", { name: "Create issue" }));

    // Remaining file (fileC, originally upload:3) is re-indexed to upload:1 in the submitted body!
    await waitFor(() => expect(mockedCreateIssue).toHaveBeenCalledOnce());
    expect(mockedCreateIssue).toHaveBeenCalledWith(
      expect.objectContaining({
        title: "With screenshot",
        body: "Keep this:\n![second.png](upload:1)",
      }),
      [fileC],
    );
    expect(revokeObjectURL).toHaveBeenCalledWith("blob:http://localhost/staged-3");
    unmount();
  });

  it("persists draft across reload, supports Discard draft, and keeps state on ApiError", async () => {
    const first = render(NewIssuePage, { projects, onCreated: vi.fn(), onCancel: vi.fn() });

    await fireEvent.change(screen.getByLabelText("Project"), { target: { value: "2" } });
    await screen.findByLabelText("ui");
    await fireEvent.click(screen.getByLabelText("ui"));
    await fireEvent.input(screen.getByLabelText("Title"), { target: { value: "Saved draft title" } });
    await fireEvent.input(screen.getByLabelText("Description"), { target: { value: "Saved draft body" } });
    await fireEvent.change(screen.getByLabelText("Assignee"), { target: { value: "" } });
    await fireEvent.input(screen.getByLabelText("Branch or commit"), { target: { value: "feat/refs" } });
    first.unmount();

    // Simulate reload.
    newIssueDraft.reload();
    const onCancel = vi.fn();
    render(NewIssuePage, { projects, onCreated: vi.fn(), onCancel });

    expect(screen.getByLabelText<HTMLSelectElement>("Project").value).toBe("2");
    expect(screen.getByLabelText<HTMLInputElement>("Title").value).toBe("Saved draft title");
    expect(screen.getByLabelText<HTMLTextAreaElement>("Description").value).toBe("Saved draft body");
    expect(screen.getByLabelText<HTMLSelectElement>("Assignee").value).toBe("");
    expect(screen.getByLabelText<HTMLInputElement>("Branch or commit").value).toBe("feat/refs");
    expect((await screen.findByLabelText<HTMLInputElement>("ui")).checked).toBe(true);

    // Failed submit shows inline error and keeps form state intact.
    mockedCreateIssue.mockRejectedValueOnce(new ApiError(500, "Board failed."));
    await fireEvent.click(screen.getByRole("button", { name: "Create issue" }));
    expect(within(screen.getByRole("alert")).getByText("Board failed.")).toBeTruthy();
    expect(screen.getByLabelText<HTMLInputElement>("Title").value).toBe("Saved draft title");

    // Cancel invokes callback without wiping saved draft.
    await fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(onCancel).toHaveBeenCalledOnce();
    expect(localStorage.getItem("ilgampan.new-issue.v1")).not.toBeNull();

    // Discard clears draft and resets fields.
    await fireEvent.click(screen.getByRole("button", { name: "Discard draft" }));
    expect(screen.getByLabelText<HTMLInputElement>("Title").value).toBe("");
    expect(screen.getByLabelText<HTMLTextAreaElement>("Description").value).toBe("");
    expect(screen.getByLabelText<HTMLSelectElement>("Assignee").value).toBe("agent");
    expect(localStorage.getItem("ilgampan.new-issue.v1")).toBeNull();
  });
});
