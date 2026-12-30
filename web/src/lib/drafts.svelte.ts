// Keeps what the user has written but not posted, for each comment box and each review, in this browser.
//
// Every change is saved at once. Tabs that show the same draft follow each other through the "storage" event. If two
// tabs did change it at the same time, their changes are merged, so that no text disappears.
import { getIssueById, mediaUrl } from "./api";
import type { Attachment, Mark, Verdict } from "./types";

export interface Answer {
  mark: Mark;
  note: string;
}

export interface DraftContent {
  text: string;
  /** Chosen, but not posted. Only for a review. */
  verdict: Verdict;
  /** Uploaded, and waiting to be claimed by a comment. */
  files: readonly Attachment[];
  /** By the id of the checklist item. Only for a verdict. */
  answers: Readonly<Record<number, Answer>>;
}

/** An unfinished upload. It lives only as long as the page. */
export interface Upload {
  key: number;
  file: File;
  /** Stands in the text until the picture is there. Empty if the file belongs only to the list. */
  placeholder: string;
  error: string;
  canRetry: boolean;
  abort: AbortController;
}

const PREFIX = "ilgampan.draft.v1.";
const KEEP_MS = 30 * 24 * 60 * 60 * 1000;
const EMPTY: DraftContent = { text: "", verdict: "", files: [], answers: {} };
const NO_ANSWER: Answer = { mark: "", note: "" };

const withFiles = (list: readonly Attachment[], more: readonly Attachment[]) => [
  ...list,
  ...more.filter((f) => !list.some((old) => old.id === f.id)),
];
const isEmpty = (c: DraftContent) => !c.text.trim() && !c.verdict && !c.files.length && !Object.keys(c.answers).length;

export class Draft {
  readonly key: string;
  readonly issueId: number;
  private readonly store: DraftStore;
  private content: DraftContent;
  /** What the storage held when this tab last looked. */
  private stored: string | null;
  private base: DraftContent;

  /** True from the first change until the draft is posted, moved or discarded, even if the text is empty for a moment. */
  started: boolean;
  /** True while posting. */
  busy = $state(false);
  uploads = $state.raw<readonly Upload[]>([]);
  /**
   * Placeholders of uploads that are over, and what belongs there now: the picture, or nothing. The text field follows
   * when it can. They are remembered after that, because undo can bring a placeholder back.
   */
  finished = $state.raw<ReadonlyMap<string, string>>(new Map());
  /** The names of files that the board no longer has. */
  lost = $state.raw<readonly string[]>([]);

  constructor(store: DraftStore, key: string, issueId: number) {
    this.store = store;
    this.key = key;
    this.issueId = issueId;
    this.stored = store.read(key);
    this.base = parse(this.stored)?.content ?? EMPTY;
    this.content = $state.raw(this.base);
    this.started = $state(!isEmpty(this.base));
  }

  get text(): string {
    return this.content.text;
  }
  set text(text: string) {
    this.change({ ...this.content, text });
  }
  get verdict(): Verdict {
    return this.content.verdict;
  }
  set verdict(verdict: Verdict) {
    this.change({ ...this.content, verdict });
  }
  get files(): readonly Attachment[] {
    return this.content.files;
  }
  get empty(): boolean {
    return isEmpty(this.content);
  }
  /** False if closing the page would lose this draft, because the browser refuses to store it. */
  get kept(): boolean {
    return this.empty || !this.store.failing;
  }
  /** To pass to `posted` later. It never changes, and has no placeholders. */
  get snapshot(): DraftContent {
    return this.settled(this.content);
  }
  /** The text as it would be posted, but with `pending` in the place of each upload that isn't done. */
  textWith(pending: (upload: Upload) => string): string {
    let text = this.content.text;
    for (const upload of this.uploads) {
      if (!this.finished.has(upload.placeholder)) text = swapped(text, upload.placeholder, pending(upload));
    }
    for (const [placeholder, picture] of this.finished) text = swapped(text, placeholder, picture);
    return text;
  }

  /** The upload with this placeholder is over. `picture` is its Markdown, or empty if there is none. */
  finish(placeholder: string, picture: string) {
    if (placeholder) this.finished = new Map([...this.finished, [placeholder, picture]]);
  }

  answer(itemId: number): Answer {
    return this.content.answers[itemId] ?? NO_ANSWER;
  }

  setAnswer(itemId: number, change: Partial<Answer>) {
    const { [itemId]: old = NO_ANSWER, ...others } = this.content.answers;
    const answer = { ...old, ...change };
    this.change({ ...this.content, answers: hasAnswer(answer) ? { ...others, [itemId]: answer } : others });
  }

  addFile(file: Attachment) {
    this.change({ ...this.content, files: withFiles(this.files, [file]) });
  }

  removeFile(id: number) {
    this.change({ ...this.content, files: this.files.filter((f) => f.id !== id) });
  }

  /** Adds text and files after what is there already. */
  append(text: string, files: readonly Attachment[]) {
    const before = this.text.trim() ? `${this.text.trimEnd()}\n\n` : "";
    this.change({ ...this.content, text: text ? before + text : this.text, files: withFiles(this.files, files) });
  }

  /** Removes what was posted or moved. Anything written since, for example in another tab, stays. */
  posted(content: DraftContent) {
    this.follow();
    const now = this.content;
    const gone = new Set(content.files.map((f) => f.id));
    const answers = Object.entries(now.answers).filter(([id, a]) => {
      const old = content.answers[Number(id)];
      return !old || old.mark !== a.mark || old.note !== a.note;
    });
    this.change({
      text: this.snapshot.text === content.text ? "" : now.text,
      verdict: now.verdict === content.verdict ? "" : now.verdict,
      files: now.files.filter((f) => !gone.has(f.id)),
      answers: Object.fromEntries(answers),
    });
    this.started = !this.empty;
    this.lost = [];
  }

  /**
   * Drops files that can't be posted any more, and names them in `lost`. True if there were any.
   * The server deletes drafts after 24 hours. After a refusal, also look for files that were posted already.
   */
  async checkFiles(afterRefusal = false): Promise<boolean> {
    const files = this.files;
    if (!files.length) return false;
    const posted = new Set<number>();
    if (afterRefusal) {
      try {
        for (const a of (await getIssueById(this.issueId)).attachments) posted.add(a.id);
      } catch {
        // Then only missing files are found.
      }
    }
    const missing = await Promise.all(files.map(async (f) => posted.has(f.id) || (await isGone(f.id))));
    const lost = files.filter((_, i) => missing[i]);
    if (!lost.length) return false;
    const ids = new Set(lost.map((f) => f.id));
    this.lost = [...new Set([...this.lost, ...lost.map((f) => f.filename)])];
    this.change({ ...this.content, files: this.files.filter((f) => !ids.has(f.id)) });
    return true;
  }

  /** Takes over what another tab saved. */
  follow() {
    const raw = this.store.read(this.key);
    if (raw === this.stored) return;
    const theirs = this.theirs(raw);
    const merged = merge(this.base, this.content, theirs);
    this.stored = raw;
    this.base = theirs;
    this.content = merged;
    this.started = !isEmpty(merged);
    if (!same(merged, theirs)) this.save();
  }

  private change(next: DraftContent) {
    this.content = next;
    if (!isEmpty(next)) this.started = true;
    const raw = this.store.read(this.key);
    if (raw !== this.stored) {
      this.content = merge(this.base, next, this.theirs(raw));
    }
    this.save();
  }

  /** Placeholders mean nothing to another tab, or after a reload. */
  private settled(content: DraftContent): DraftContent {
    const text = this.textWith(() => "");
    return text === content.text ? content : { ...content, text };
  }

  /** The storage has no placeholders. If the text there is still ours, that isn't a change. */
  private theirs(raw: string | null): DraftContent {
    const content = parse(raw)?.content ?? EMPTY;
    const ours = parse(this.stored)?.content.text ?? "";
    return content.text === ours ? { ...content, text: this.base.text } : content;
  }

  private save() {
    const content = this.settled(this.content);
    const raw = isEmpty(content) ? null : JSON.stringify({ saved: this.store.now(), ...content });
    if (!this.store.write(this.key, raw)) return;
    this.stored = raw;
    this.base = raw === null ? EMPTY : this.content;
  }
}

export class DraftStore {
  readonly now: () => number;
  private readonly storage: Storage | null;
  private readonly open = new Map<string, Draft>();
  /** True if the browser has no storage, or refused the last change. */
  failing = $state(false);

  constructor(storage: Storage | null, now: () => number = Date.now) {
    this.storage = storage;
    this.now = now;
    this.failing = !storage;
    this.forgetOld();
  }

  comment(issueId: number): Draft {
    return this.get(`${PREFIX}comment.${issueId}`, issueId);
  }

  verdict(issueId: number, reviewId: number): Draft {
    return this.get(`${PREFIX}verdict.${issueId}.${reviewId}`, issueId);
  }

  /** Call when another tab changed the storage. */
  follow(key: string | null = null) {
    if (key !== null) this.open.get(key)?.follow();
    else for (const draft of this.open.values()) draft.follow();
  }

  /** For tests: as if the page were loaded again. */
  reload() {
    this.open.clear();
  }

  read(key: string): string | null {
    try {
      return this.storage?.getItem(key) ?? null;
    } catch {
      return null;
    }
  }

  write(key: string, value: string | null): boolean {
    if (!this.storage) return false;
    try {
      if (value === null) this.storage.removeItem(key);
      else this.storage.setItem(key, value);
      this.failing = false;
    } catch {
      this.failing = true;
    }
    return !this.failing;
  }

  // The same object for each caller, so that a finished upload finds its draft after the user has left the page.
  private get(key: string, issueId: number): Draft {
    let draft = this.open.get(key);
    if (!draft) this.open.set(key, (draft = new Draft(this, key, issueId)));
    return draft;
  }

  private forgetOld() {
    try {
      const keys = Array.from({ length: this.storage?.length ?? 0 }, (_, i) => this.storage!.key(i)!);
      for (const key of keys) {
        if (!key.startsWith(PREFIX)) continue;
        const draft = parse(this.storage!.getItem(key));
        if (!draft || draft.saved < this.now() - KEEP_MS) this.storage!.removeItem(key);
      }
    } catch {
      // Old drafts do no harm.
    }
  }
}

// Placeholders

/** Where `placeholder` is in the text. If nothing takes its place, that includes the line it has for itself. */
export function placeholderRange(text: string, placeholder: string, next: string): [from: number, to: number] | null {
  const from = placeholder ? text.indexOf(placeholder) : -1;
  if (from < 0) return null;
  const to = from + placeholder.length;
  const ownLine = (from === 0 || text[from - 1] === "\n") && text[to] === "\n";
  return [from, !next && ownLine ? to + 1 : to];
}

export function swapped(text: string, placeholder: string, next: string): string {
  for (let range; (range = placeholderRange(text, placeholder, next)); ) {
    text = text.slice(0, range[0]) + next + text.slice(range[1]);
  }
  return text;
}

// Reading and merging

const isRecord = (value: unknown): value is Record<string, unknown> => typeof value === "object" && value !== null;
const isMark = (value: unknown): value is Mark => value === "" || value === "pass" || value === "fail";
const isVerdict = (value: unknown): value is Verdict =>
  value === "" || value === "green" || value === "amber" || value === "red";
const hasAnswer = (a: Answer) => a.mark !== "" || a.note.trim() !== "";
const isFile = (value: unknown): value is Attachment =>
  isRecord(value) && typeof value.id === "number" && typeof value.filename === "string";

function parse(raw: string | null): { saved: number; content: DraftContent } | null {
  if (raw === null) return null;
  try {
    const value: unknown = JSON.parse(raw);
    if (!isRecord(value) || typeof value.saved !== "number") return null;
    const answers: Record<number, Answer> = {};
    for (const [id, a] of Object.entries(isRecord(value.answers) ? value.answers : {})) {
      if (isRecord(a) && isMark(a.mark) && typeof a.note === "string") answers[Number(id)] = { mark: a.mark, note: a.note };
    }
    return {
      saved: value.saved,
      content: {
        text: typeof value.text === "string" ? value.text : "",
        // Drafts from earlier versions have none.
        verdict: isVerdict(value.verdict) ? value.verdict : "",
        files: Array.isArray(value.files) ? value.files.filter(isFile) : [],
        answers,
      },
    };
  } catch {
    return null;
  }
}

/** `base` is what both sides started from. Where both changed the same text, the result has both. */
export function merge(base: DraftContent, mine: DraftContent, theirs: DraftContent): DraftContent {
  const has = (list: readonly Attachment[], id: number) => list.some((f) => f.id === id);
  const answers: Record<number, Answer> = {};
  for (const key of new Set([...Object.keys(theirs.answers), ...Object.keys(mine.answers)])) {
    const id = Number(key);
    const [b, m, t] = [base, mine, theirs].map((c) => c.answers[id] ?? NO_ANSWER);
    const answer = { mark: m.mark !== b.mark ? m.mark : t.mark, note: mergeText(b.note, m.note, t.note) };
    if (hasAnswer(answer)) answers[id] = answer;
  }
  return {
    text: mergeText(base.text, mine.text, theirs.text),
    verdict: mine.verdict !== base.verdict ? mine.verdict : theirs.verdict,
    files: [
      ...theirs.files.filter((f) => has(mine.files, f.id) || !has(base.files, f.id)),
      ...mine.files.filter((f) => !has(theirs.files, f.id) && !has(base.files, f.id)),
    ],
    answers,
  };
}

function mergeText(base: string, mine: string, theirs: string): string {
  if (mine === base || theirs.includes(mine)) return theirs;
  if (theirs === base || mine.includes(theirs)) return mine;
  return `${mine}\n\n${theirs}`;
}

const same = (a: DraftContent, b: DraftContent) => JSON.stringify(a) === JSON.stringify(b);

/** False if the board can't be reached, because the file may still be there. */
async function isGone(id: number): Promise<boolean> {
  try {
    return (await fetch(mediaUrl(id), { method: "HEAD" })).status === 404;
  } catch {
    return false;
  }
}

function browserStorage(): Storage | null {
  try {
    return window.localStorage;
  } catch {
    return null;
  }
}

/** A draft that lives only as long as whatever uses it, for text that is edited in place. */
export function temporaryDraft(text: string): Draft {
  const draft = new DraftStore(null).comment(0);
  draft.text = text;
  return draft;
}

export const drafts = new DraftStore(browserStorage());
window.addEventListener("storage", (event) => drafts.follow(event.key));
// A tab that the browser had frozen may have missed changes.
document.addEventListener("visibilitychange", () => document.hidden || drafts.follow());
