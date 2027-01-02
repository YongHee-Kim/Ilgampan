import { fireEvent, render, screen, within } from "@testing-library/svelte";
import { expect, it, vi } from "vitest";
import UserGuide from "./UserGuide.svelte";

it("shows the guide, with links that work on the board", async () => {
  Element.prototype.scrollIntoView = vi.fn();
  render(UserGuide);
  const headings = screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent);
  const buttons = within(screen.getByRole("navigation", { name: "Sections" })).getAllByRole("button");
  expect(buttons.map((b) => b.textContent)).toEqual(headings);
  expect(headings).toContain("Connect Agents");
  expect(screen.getByText(/claude mcp add/)).toBeTruthy();
  expect(screen.getAllByRole("heading", { level: 1 })).toHaveLength(1);

  for (const link of screen.getAllByRole("link")) expect(link.getAttribute("href")).toMatch(/^https?:\/\//);
  expect(document.querySelector("article")!.textContent).not.toContain("](");

  await fireEvent.click(buttons[2]);
  expect(document.activeElement?.textContent).toBe(headings[2]);
});
