export interface Toast {
  id: number;
  text: string;
  tone: "info" | "error";
  /** Makes the toast a link, such as "#/issues/piano/42". */
  href?: string;
}

let nextId = 1;
let items = $state.raw<Toast[]>([]);

export const toasts = {
  get items(): Toast[] {
    return items;
  },
};

export function dismissToast(id: number) {
  items = items.filter((t) => t.id !== id);
}

/** Shows a short message. Errors stay a little longer. */
export function showToast(text: string, options: { tone?: Toast["tone"]; href?: string } = {}): number {
  const id = nextId++;
  const tone = options.tone ?? "info";
  items = [...items, { id, text, tone, href: options.href }];
  setTimeout(() => dismissToast(id), tone === "error" ? 10_000 : 6_000);
  return id;
}
