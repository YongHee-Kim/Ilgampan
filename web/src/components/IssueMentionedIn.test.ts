import { render, screen } from "@testing-library/svelte";
import { describe, expect, it } from "vitest";
import type { IssueRef } from "../lib/types";
import IssueMentionedIn from "./IssueMentionedIn.svelte";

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

describe("IssueMentionedIn", () => {
  it("renders nothing when refs is empty", () => {
    const { container } = render(IssueMentionedIn, { refs: [] });
    expect(container.textContent?.trim()).toBe("");
    expect(screen.queryByRole("region", { name: "Mentioned in" })).toBeNull();
  });

  it("renders status badges, issue numbers, and links to each referencing issue", () => {
    render(IssueMentionedIn, {
      refs: [
        makeRef(14, { title: "Issue references", status: "in_progress" }),
        makeRef(15, { title: "Full new issue page", status: "closed" }),
      ],
    });

    expect(screen.getByRole("region", { name: "Mentioned in" })).toBeTruthy();
    expect(screen.getByRole("heading", { name: "Mentioned in" })).toBeTruthy();
    expect(screen.getByText("In progress")).toBeTruthy();
    expect(screen.getByText("Closed")).toBeTruthy();

    const link14 = screen.getByRole("link", { name: /#14 Issue references/ });
    expect(link14.getAttribute("href")).toBe("#/issues/board/14");

    const link15 = screen.getByRole("link", { name: /#15 Full new issue page/ });
    expect(link15.getAttribute("href")).toBe("#/issues/board/15");
  });
});
