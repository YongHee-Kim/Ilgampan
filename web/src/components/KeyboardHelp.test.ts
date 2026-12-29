import { fireEvent, render, screen } from "@testing-library/svelte";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import Sidebar from "./Sidebar.svelte";

beforeEach(() => {
  // jsdom can't open dialogs.
  HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) {
    this.open = true;
  };
  render(Sidebar, { projects: [], route: { name: "queue" }, onChanged: vi.fn() });
});
afterEach(() => void (document.body.innerHTML = ""));

const help = () => screen.queryByRole("dialog", { name: "Keyboard shortcuts" });

it("opens with ? and from the sidebar, and closes", async () => {
  await fireEvent.keyDown(document.body, { key: "?", shiftKey: true });
  expect(help()?.textContent).toContain("Ctrl+Enter");
  await fireEvent(help()!, new Event("close")); // What the browser sends after Escape
  expect(help()).toBeNull();
  await fireEvent.click(screen.getByRole("button", { name: "Keyboard shortcuts" }));
  expect(help()).toBeTruthy();
});

it("leaves ? alone while typing, with Ctrl, or in a dialog", async () => {
  for (const html of ["<input>", "<input type='search'>", "<textarea></textarea>", "<select></select>"]) {
    const holder = document.body.appendChild(document.createElement("div"));
    holder.innerHTML = html;
    await fireEvent.keyDown(holder.firstElementChild!, { key: "?" });
    expect(help()).toBeNull();
  }
  await fireEvent.keyDown(document.body, { key: "?", ctrlKey: true });
  expect(help()).toBeNull();
  document.body.appendChild(document.createElement("dialog")).open = true;
  await fireEvent.keyDown(document.body, { key: "?" });
  expect(help()).toBeNull();
});
