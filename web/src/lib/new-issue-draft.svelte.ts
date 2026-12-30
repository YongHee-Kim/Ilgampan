// Persists the New Issue form draft in localStorage and rewrites staged `upload:N` Markdown addresses on submit.
import { Marked } from "marked";
import type { Assignee } from "./types";

export interface NewIssueDraftData {
  projectId: number | undefined;
  title: string;
  body: string;
  labels: string[];
  assignee: Assignee;
  repoRef: string;
}

const STORAGE_KEY = "ilgampan.new-issue.v1";
const EMPTY: NewIssueDraftData = {
  projectId: undefined,
  title: "",
  body: "",
  labels: [],
  assignee: "agent",
  repoRef: "",
};

const isRecord = (value: unknown): value is Record<string, unknown> => typeof value === "object" && value !== null;
const isAssignee = (value: unknown): value is Assignee => value === "" || value === "human" || value === "agent";

function isEmpty(data: NewIssueDraftData): boolean {
  return (
    data.projectId === undefined &&
    !data.title.trim() &&
    !data.body.trim() &&
    data.labels.length === 0 &&
    data.assignee === "agent" &&
    !data.repoRef.trim()
  );
}

function parse(raw: string | null): NewIssueDraftData {
  if (raw === null) return { ...EMPTY, labels: [] };
  try {
    const value: unknown = JSON.parse(raw);
    if (!isRecord(value)) return { ...EMPTY, labels: [] };
    const projectId =
      typeof value.projectId === "number" && Number.isSafeInteger(value.projectId) && value.projectId > 0
        ? value.projectId
        : undefined;
    const labels = Array.isArray(value.labels) ? value.labels.filter((l): l is string => typeof l === "string") : [];
    return {
      projectId,
      title: typeof value.title === "string" ? value.title : "",
      body: typeof value.body === "string" ? value.body : "",
      labels,
      assignee: isAssignee(value.assignee) ? value.assignee : "agent",
      repoRef: typeof value.repoRef === "string" ? value.repoRef : "",
    };
  } catch {
    return { ...EMPTY, labels: [] };
  }
}

function browserStorage(): Storage | null {
  try {
    return window.localStorage;
  } catch {
    return null;
  }
}

export class NewIssueDraft {
  private readonly storage: Storage | null;
  private data: NewIssueDraftData;
  /** True if the browser has no storage or refused the last write. */
  failing = $state(false);

  constructor(storage: Storage | null = browserStorage()) {
    this.storage = storage;
    this.failing = !storage;
    this.data = $state.raw(this.read());
  }

  get projectId(): number | undefined {
    return this.data.projectId;
  }
  set projectId(projectId: number | undefined) {
    this.update({ projectId });
  }

  get title(): string {
    return this.data.title;
  }
  set title(title: string) {
    this.update({ title });
  }

  get body(): string {
    return this.data.body;
  }
  set body(body: string) {
    this.update({ body });
  }

  get labels(): readonly string[] {
    return this.data.labels;
  }
  set labels(labels: readonly string[]) {
    this.update({ labels: [...labels] });
  }

  get assignee(): Assignee {
    return this.data.assignee;
  }
  set assignee(assignee: Assignee) {
    this.update({ assignee });
  }

  get repoRef(): string {
    return this.data.repoRef;
  }
  set repoRef(repoRef: string) {
    this.update({ repoRef });
  }

  get empty(): boolean {
    return isEmpty(this.data);
  }

  clear() {
    this.data = { ...EMPTY, labels: [] };
    this.write(null);
  }

  /** Re-reads from storage (used when testing reloads). */
  reload() {
    this.data = this.read();
  }

  private update(patch: Partial<NewIssueDraftData>) {
    const next: NewIssueDraftData = { ...this.data, ...patch };
    this.data = next;
    this.write(isEmpty(next) ? null : JSON.stringify(next));
  }

  private read(): NewIssueDraftData {
    try {
      return parse(this.storage?.getItem(STORAGE_KEY) ?? null);
    } catch {
      return { ...EMPTY, labels: [] };
    }
  }

  private write(value: string | null) {
    if (!this.storage) {
      this.failing = true;
      return;
    }
    try {
      if (value === null) this.storage.removeItem(STORAGE_KEY);
      else this.storage.setItem(STORAGE_KEY, value);
      this.failing = false;
    } catch {
      this.failing = true;
    }
  }
}

export const newIssueDraft = new NewIssueDraft();

// Rewrites `upload:N` Markdown link and image addresses to match re-indexed staged files.

const uploadMarked = new Marked({ gfm: true, breaks: true });
const UPLOAD_NAME = /upload:([1-9]\d{0,8})(?!\d)/g;

/**
 * Rewrites `upload:old` addresses in Markdown links and images to `upload:new` according to `oldToNew`,
 * ignoring code blocks and inline code. Any previously staged id in `removedIds` is cleared so it cannot
 * collide with a re-indexed file.
 */
export function rewriteUploadRefs(
  text: string,
  oldToNew: ReadonlyMap<number, number>,
  removedIds: ReadonlySet<number> = new Set(),
): string {
  let count = 0;
  const marker = (index: number) => `upload:n${index}n`;
  const markedText = text.replace(UPLOAD_NAME, () => marker(count++));
  if (!count) return text;

  let tokens: ReturnType<typeof uploadMarked.lexer>;
  try {
    tokens = uploadMarked.lexer(markedText);
  } catch {
    return text;
  }

  const addresses = new Set(Object.values(tokens.links).map((link) => link.href));
  uploadMarked.walkTokens(tokens, (token) => {
    if ((token.type === "link" || token.type === "image") && token.raw !== `<${token.href}>`) {
      addresses.add(token.href);
    }
  });

  let index = 0;
  return text.replace(UPLOAD_NAME, (whole, numStr: string) => {
    if (!addresses.has(marker(index++))) return whole;
    const oldId = Number(numStr);
    const mapped = oldToNew.get(oldId);
    if (mapped !== undefined) return `upload:${mapped}`;
    if (removedIds.has(oldId)) return "";
    return whole;
  });
}
