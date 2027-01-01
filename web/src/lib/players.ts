// Web players: they play the files that browsers can't, such as sheet music. See docs/web-player-contract.md.
import { listPlayers } from "./api";
import type { Playable } from "./playback-media";
import type { Attachment, WebPlayer } from "./types";

/** What a player's `mount` gives. */
export interface MountedPlayer extends Playable {
  /** What it couldn't play as written, such as a missing instrument. */
  readonly warnings: readonly string[];
}

interface PlayerModule {
  mount(element: HTMLElement, file: { name: string; bytes: ArrayBuffer }): Promise<MountedPlayer>;
}

/** Long enough for all files of a page, and short enough to notice a player that was just installed. */
const KEEP_MS = 5000;
let kept: { list: Promise<WebPlayer[]>; until: number } | null = null;

/** The player for a file, or null. It never rejects: without an answer, the file is just a download. */
export async function findPlayer({ ext }: Pick<Attachment, "ext">): Promise<WebPlayer | null> {
  if (!kept || Date.now() > kept.until) {
    kept = { list: listPlayers().catch(() => []), until: Date.now() + KEEP_MS };
  }
  return (await kept.list).find((p) => p.extensions.includes(ext.toLowerCase())) ?? null;
}

const importModule = (url: string) => import(/* @vite-ignore */ url) as Promise<PlayerModule>;

/** Opens a file in a player. Rejects with a message for the user. */
export async function mountPlayer(
  player: WebPlayer,
  file: Pick<Attachment, "url" | "filename">,
  element: HTMLElement,
  load = importModule,
): Promise<MountedPlayer> {
  // With the version in its address, a player that was replaced is loaded again without reloading the page.
  const module = load(`${player.entry_url}?v=${encodeURIComponent(player.version)}`).catch(() => {
    throw new Error(`The player ${player.name} couldn't be loaded.`);
  });
  const [{ mount }, bytes] = await Promise.all([module, download(file.url)]);
  return mount(element, { name: file.filename, bytes });
}

async function download(url: string): Promise<ArrayBuffer> {
  const response = await fetch(url).catch(() => null);
  if (!response) throw new Error("Can't reach the board to load the file.");
  if (response.status === 404) throw new Error("The file is missing from the board.");
  if (!response.ok) throw new Error("The board couldn't read the file.");
  return response.arrayBuffer();
}
