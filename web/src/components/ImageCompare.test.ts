import { fireEvent, render, screen } from "@testing-library/svelte";
import { beforeEach, expect, it, vi } from "vitest";
import { seededStore } from "../../mock/seed";
import ImageCompare from "./ImageCompare.svelte";

const WIDTH = 400;
let box: HTMLElement;
let captured: number[];

beforeEach(() => {
  captured = [];
  // jsdom has no layout and no pointer capture.
  vi.spyOn(Element.prototype, "getBoundingClientRect").mockReturnValue(new DOMRect(100, 0, WIDTH, 250));
  vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(WIDTH);
  Element.prototype.setPointerCapture = (id) => void captured.push(id);
  const store = seededStore();
  const { id } = store.listIssues(new URLSearchParams("status=review")).find((i) => i.title.includes("light"))!;
  render(ImageCompare, { name: "evening light", versions: store.getIssue(id).attachments });
});

async function open(mode: string) {
  await fireEvent.click(screen.getByRole("button", { name: mode }));
  box = screen.getAllByRole("img")[0].parentElement!;
}
const range = () => screen.getByRole<HTMLInputElement>("slider");
const pointer = (type: "Down" | "Move" | "Up", clientX: number, more = {}) =>
  fireEvent[`pointer${type}`](box, { pointerId: 1, pointerType: "mouse", button: 0, clientX, ...more });
const release = () => fireEvent.lostPointerCapture(box, { pointerId: 1 });

it("moves the line to the pointer, and only while it is held", async () => {
  await open("Slider");
  expect(range().getAttribute("aria-label")).toBe("Slider in evening light");
  await pointer("Move", 200);
  expect(range().value).toBe("50");
  await pointer("Down", 200);
  expect(range().value).toBe("25");
  expect(captured).toEqual([1]);
  await pointer("Move", 400);
  expect(range().value).toBe("75");
  expect(range().getAttribute("aria-valuetext")).toBe("75% before, 25% after");
  await pointer("Move", 900);
  expect(range().value).toBe("100");
  await pointer("Move", 150, { pointerId: 2 });
  await release();
  await pointer("Move", 200);
  expect(range().value).toBe("100");
});

it("leaves the line alone while a finger scrolls the page, but moves it on a tap", async () => {
  await open("Slider");
  const touch = { pointerType: "touch" };
  await pointer("Down", 200, touch);
  await release(); // The browser took over to scroll.
  expect(range().value).toBe("50");
  await pointer("Down", 200, touch);
  await pointer("Up", 200, touch);
  expect(range().value).toBe("25");
});

it("fades by how far the pointer moves in onion skin", async () => {
  await open("Onion skin");
  expect(screen.queryByText("Drag to fade")).not.toBeNull();
  await pointer("Down", 450);
  await pointer("Up", 450);
  await release();
  expect(range().value).toBe("50");
  await pointer("Down", 450);
  await pointer("Move", 400);
  expect(range().value).toBe("25");
  expect(range().getAttribute("aria-valuetext")).toBe("25%");
  expect(screen.queryByText("Drag to fade")).toBeNull();
  // Past the end, turning back works at once.
  await pointer("Move", 100);
  await pointer("Move", 120);
  expect(range().value).toBe("10");
});

it("still works with the slider itself, and ignores other mouse buttons", async () => {
  await open("Onion skin");
  await pointer("Down", 200, { button: 2 });
  await pointer("Move", 300);
  expect(range().value).toBe("50");
  await fireEvent.input(range(), { target: { value: "80" } });
  expect(screen.getAllByRole("img")[1].style.opacity).toBe("0.8");
});
