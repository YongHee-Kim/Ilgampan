import { ApiError, checkForUpdate, getUpdate, installUpdate } from "./api";
import type { UpdateStatus } from "./types";

const POLL_MS = 500;
/** The board answers again well before this, unless the new version doesn't start. */
const RESTART_LIMIT_MS = 60_000;

const RELEASES = "https://github.com/YongHee-Kim/Ilgampan/releases";

const messageOf = (err: unknown) => (err instanceof ApiError ? err.message : "Something went wrong.");

/** The version of the board, and replacing it with a newer release. Nothing is checked or downloaded by itself. */
export class BoardUpdate {
  status = $state.raw<UpdateStatus | null>(null);
  checking = $state(false);
  /** Whether a check has ended well since the page was opened. */
  checked = $state(false);
  #error = $state("");

  readonly error = $derived(this.#error || this.status?.error || "");
  readonly busy = $derived(this.status?.state === "downloading" || this.status?.state === "restarting");
  readonly percent = $derived(
    this.status?.total ? Math.min(100, Math.round((this.status.downloaded / this.status.total) * 100)) : 0,
  );
  /** The notes of the newer release if there is one, else of this version. A local build has none, so it gets the list. */
  readonly notesUrl = $derived.by(() => {
    if (this.status?.available && this.status.notes_url) return this.status.notes_url;
    return this.status?.can_update ? `${RELEASES}/tag/${this.status.version}` : RELEASES;
  });

  #reload: () => void;
  #loading: Promise<void> | undefined;
  #following = false;

  /** `reload` loads the page again, for the new version. */
  constructor(reload = () => location.reload()) {
    this.#reload = reload;
  }

  /** Asks the board for its version, once. */
  load(): Promise<void> {
    return (this.#loading ??= getUpdate().then(
      (status) => {
        this.status = status;
        if (this.busy) this.#follow(status.version);
      },
      (err) => {
        this.#error = messageOf(err);
        this.#loading = undefined;
      },
    ));
  }

  async check() {
    this.checking = true;
    this.#error = "";
    try {
      this.status = await checkForUpdate();
      this.checked = true;
    } catch (err) {
      this.#error = messageOf(err);
    } finally {
      this.checking = false;
    }
  }

  async install() {
    this.#error = "";
    try {
      this.status = await installUpdate();
      this.#follow(this.status.version);
    } catch (err) {
      this.#error = messageOf(err);
    }
  }

  /** Asks until the board has another version than `from`. While it restarts, it doesn't answer. */
  #follow(from: string) {
    if (this.#following) return;
    this.#following = true;
    let silentSince = 0;
    const end = (error = "") => {
      this.#following = false;
      this.#error = error;
    };
    const ask = async () => {
      try {
        const next = await getUpdate();
        if (next.version !== from) return this.#reload();
        this.status = next;
        // After a failed start the old version is back, and knows nothing of the update.
        if (silentSince && next.state === "idle") return end("The new version didn't start, so the old one is running again.");
        if (next.state === "error") return end();
      } catch {
        silentSince ||= Date.now();
        if (Date.now() - silentSince > RESTART_LIMIT_MS) return end("The board didn't come back. Start Ilgampan.exe again.");
      }
      setTimeout(ask, POLL_MS);
    };
    setTimeout(ask, POLL_MS);
  }
}

/** Shared by the footer and the settings. */
export const boardUpdate = new BoardUpdate();
