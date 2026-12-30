import { fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import { afterEach, expect, it, vi } from "vitest";
import { seededStore } from "../../mock/seed";
import { ApiError, createIssue } from "../lib/api";
import IssueList from "./IssueList.svelte";
import IssueListLabel from "./IssueListLabel.svelte";

vi.mock("../lib/api", async (original) => ({
  ...(await original<typeof import("../lib/api")>()),
  createIssue: vi.fn(),
}));

const store = seededStore();
const props = () => ({
  heading: "Piano synth",
  issues: store.listIssues(new URLSearchParams("project_id=1")),
  emptyText: "",
  filter: { project_id: 1, status: "open" as const },
  showFilter: true,
  projects: store.listProjects(),
});
afterEach(() => void (location.hash = ""));

it("adds a clicked label to the filter", () => {
  render(IssueList, props());
  const link = screen.getByRole("link", { name: "bass" });
  expect(link.getAttribute("href")).toBe("#/issues?project_id=1&status=open&label=bass");
  expect(link.title).toBe("Show issues labelled bass");
});

it("shows a label in its colour with its description, also without a link", async () => {
  const label = { name: "bug", colour: "#d73a4a", description: "Something isn't working" };
  const view = render(IssueListLabel, { label, filter: { sort: "newest", assignee: "none" } });
  const link = screen.getByRole("link", { name: "bug" });
  expect(link.getAttribute("href")).toBe("#/issues?sort=newest&assignee=none&label=bug");
  expect(link.title).toBe("Something isn't working");
  expect(link.style.getPropertyValue("--label-colour").trim()).toBe("#d73a4a");

  await view.rerender({ label, link: false });
  expect(screen.queryByRole("link")).toBeNull();
  expect(screen.getByText("bug").title).toBe("Something isn't working");
  await view.rerender({ label: { ...label, description: "" }, link: false });
  expect(screen.getByText("bug").title).toBe("Label: bug");
});

it("hides the last verdict while a newer review is waiting", async () => {
  const [issue] = store.listIssues(new URLSearchParams("project_id=1"));
  const show = (status: "review" | "in_progress") => ({
    ...props(),
    issues: [{ ...issue, status, latest_verdict: "red" as const }],
  });
  const view = render(IssueList, show("review"));
  expect(screen.getByText("In review")).toBeTruthy();
  expect(screen.queryByText("Changes requested")).toBeNull();
  await view.rerender(show("in_progress"));
  expect(screen.getByText("Changes requested")).toBeTruthy();
});

it("keeps a new issue through a live update and a failed request, then opens it", async () => {
  const view = render(IssueList, props());
  await fireEvent.click(screen.getByRole("button", { name: "New issue" }));
  await fireEvent.input(screen.getByLabelText("Title"), { target: { value: "Softer hammers" } });
  await fireEvent.input(screen.getByLabelText(/^Labels/), { target: { value: "audio, dsp" } });
  store.createIssue({ project_id: 1, title: "From an agent" }, "agent", "claude");
  await view.rerender(props());
  await screen.findByRole("link", { name: "From an agent" });

  vi.mocked(createIssue).mockRejectedValueOnce(new ApiError(0, "Can't reach the board."));
  await fireEvent.click(screen.getByRole("button", { name: "Create issue" }));
  await screen.findByText("Can't reach the board.");
  expect(screen.getByLabelText<HTMLInputElement>("Title").value).toBe("Softer hammers");

  vi.mocked(createIssue).mockImplementation(async (input) => store.createIssue({ ...input }));
  await fireEvent.click(screen.getByRole("button", { name: "Create issue" }));
  await waitFor(() => expect(location.hash).toMatch(/^#\/issues\/\d+$/));
  expect(createIssue).toHaveBeenLastCalledWith({
    project_id: 1,
    title: "Softer hammers",
    body: "",
    labels: ["audio", "dsp"],
    repo_ref: "",
  });
});
