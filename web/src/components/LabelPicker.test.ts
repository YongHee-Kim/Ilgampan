import { fireEvent, render, screen } from "@testing-library/svelte";
import { expect, it, vi } from "vitest";
import type { Label } from "../lib/types";
import LabelPicker from "./LabelPicker.svelte";

const label = (id: number, name: string, colour: string, description = ""): Label => ({
  id,
  project_id: 1,
  name,
  colour,
  description,
  issue_count: 0,
});
const labels = [
  label(1, "bug", "#d73a4a", "Something isn't working"),
  label(2, "help wanted", "#008672", "Extra attention is needed"),
  label(3, "wontfix", "#ffffff"),
];

function show(selected: string[] = [], more: { disabled?: boolean; label?: string } = {}) {
  const onChange = vi.fn((names: string[]) => void view.rerender({ selected: names }));
  const view = render(LabelPicker, { labels, selected, onChange, ...more });
  return { onChange, view };
}
const box = (name: string) => screen.getByRole<HTMLInputElement>("checkbox", { name });
const names = () => screen.queryAllByRole("checkbox").map((b) => b.closest("li")!.querySelector("[id*=name]")!.textContent);
const search = () => screen.getByRole<HTMLInputElement>("searchbox", { name: "Search labels" });
const type = (value: string) => fireEvent.input(search(), { target: { value } });

it("shows each label with its colour, description and state", () => {
  const { view } = show(["help wanted"], { label: "Labels of the issue" });
  expect(screen.getByRole("group", { name: "Labels of the issue" })).toBeTruthy();
  expect(names()).toEqual(["bug", "help wanted", "wontfix"]);
  expect(labels.map((l) => box(l.name).checked)).toEqual([false, true, false]);
  expect([...view.container.querySelectorAll("[data-swatch]")].map((s) => s.getAttribute("data-swatch"))).toEqual(
    labels.map((l) => l.colour),
  );
  expect(document.getElementById(box("bug").getAttribute("aria-describedby")!)?.textContent).toBe("Something isn't working");
  expect(box("wontfix").hasAttribute("aria-describedby")).toBe(false);
});

it("adds and removes labels, in the order of the list", async () => {
  const { onChange } = show(["wontfix"]);
  await fireEvent.click(box("bug"));
  expect(onChange).toHaveBeenLastCalledWith(["bug", "wontfix"]);
  expect(box("bug").checked).toBe(true);
  await fireEvent.click(box("wontfix"));
  expect(onChange).toHaveBeenLastCalledWith(["bug"]);
  expect(box("wontfix").checked).toBe(false);
});

it("drops a chosen name that the project no longer has", async () => {
  const { onChange } = show(["deleted", "bug"]);
  await fireEvent.click(box("wontfix"));
  expect(onChange).toHaveBeenLastCalledWith(["bug", "wontfix"]);
});

it("shows what is chosen, even if the parent refuses a change", async () => {
  const onChange = vi.fn();
  render(LabelPicker, { labels, selected: ["bug"], onChange });
  await fireEvent.click(box("wontfix"));
  await fireEvent.click(box("bug"));
  expect(onChange).toHaveBeenCalledTimes(2);
  await vi.waitFor(() => expect([box("bug").checked, box("wontfix").checked]).toEqual([true, false]));
});

it("searches names and descriptions, and says when nothing matches", async () => {
  const { onChange } = show(["wontfix"]);
  await type(" HELP ");
  expect(names()).toEqual(["help wanted"]);
  await type("working");
  expect(names()).toEqual(["bug"]);
  await fireEvent.click(box("bug"));
  expect(onChange).toHaveBeenLastCalledWith(["bug", "wontfix"]); // Keeps those that are out of sight.
  expect(screen.getByRole("status").textContent?.trim()).toBe("");
  await type("nothing");
  expect(names()).toEqual([]);
  expect(screen.getByRole("status").textContent).toContain("No labels match “nothing”.");
});

it("says that a project has no labels", () => {
  render(LabelPicker, { labels: [], selected: [], onChange: vi.fn() });
  expect(screen.getByRole("status").textContent).toContain("This project has no labels.");
});

it("clears the search with Escape, and leaves the next one to a popover around it", async () => {
  show();
  const outside = vi.fn();
  document.body.addEventListener("keydown", outside, { once: true });
  await type("help");
  box("help wanted").focus();
  await fireEvent.keyDown(box("help wanted"), { key: "Escape" });
  expect(search().value).toBe("");
  expect(document.activeElement).toBe(search());
  expect(outside).not.toHaveBeenCalled();
  expect(await fireEvent.keyDown(search(), { key: "Escape" })).toBe(true); // Not prevented
  expect(outside).toHaveBeenCalledOnce();
});

it("moves with the arrow keys", async () => {
  show();
  search().focus();
  const press = async (key: string) => {
    await fireEvent.keyDown(document.activeElement!, { key });
    return document.activeElement;
  };
  expect(await press("ArrowDown")).toBe(box("bug"));
  expect(await press("ArrowDown")).toBe(box("help wanted"));
  expect(await press("End")).toBe(box("wontfix"));
  expect(await press("ArrowDown")).toBe(box("wontfix"));
  expect(await press("Home")).toBe(box("bug"));
  expect(await press("ArrowUp")).toBe(search());
});

it("chooses the only match with Enter, without submitting a form around it", async () => {
  const { onChange } = show();
  expect(await fireEvent.keyDown(search(), { key: "Enter" })).toBe(false);
  await type("w"); // Three descriptions or names have it.
  await fireEvent.keyDown(search(), { key: "Enter" });
  expect(onChange).not.toHaveBeenCalled();
  await type("wont");
  await fireEvent.keyDown(search(), { key: "Enter", isComposing: true });
  expect(onChange).not.toHaveBeenCalled();
  expect(await fireEvent.keyDown(search(), { key: "Enter" })).toBe(false);
  expect(onChange).toHaveBeenCalledExactlyOnceWith(["wontfix"]);
  expect(await fireEvent.keyDown(search(), { key: "Enter", ctrlKey: true })).toBe(true); // For the form
});

it("can be disabled", () => {
  show(["bug"], { disabled: true });
  expect(search().disabled).toBe(true);
  expect(screen.getAllByRole<HTMLInputElement>("checkbox").every((b) => b.disabled)).toBe(true);
});
