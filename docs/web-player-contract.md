# Web Player Contract

How the board plays a file type that browsers don't support. The first player is **Akbo** (`.akbo`, `.mml`, `.mid`, `.midi`), built and owned by the AkboPlayer project.

**Status:** in use since 2027-01-01. The board's side is in `internal/api/players.go` and `web/src/components/WebPlayer.svelte`. Akbo's is in the AkboPlayer repository, in `web/`.

---

## 1. Why a Web Player and Not `akbo.exe`

| | Web player | Launching `akbo.exe` |
| :--- | :--- | :--- |
| Timestamps in feedback | Works: the board can read and set the position | Not possible without adding remote control to `akbo.exe` |
| Playback | Inside the issue | In a separate window |
| Security | The board never starts programs | The board must start programs safely |
| Work needed | A browser build of `core/`, plus a small wrapper | Less at first |

`core/` looks well suited to this. It uses only the C++17 standard library, has no threads or platform code of its own, and reads files in one place (`core/session.cpp`). `banks/` is only about 38 KB.

### When to Use WAV Instead

A web player always plays with the engine and banks it was **built with**. It can't compare an old piano with a new one, and an old review would sound different after an update.

* **Judging the sound** (synthesiser or bank changes): attach WAV files rendered by `mmlsynth`. They keep the exact sound that was reviewed.
* **Judging the music** (a sheet or arrangement): attach the sheet and use the web player.

---

## 2. Files

Each player has its own folder in the board's data folder:

```text
data/players/akbo/
├── player.json
├── player.js        # ES module
└── ...              # .wasm, worker and worklet files
```

```json
{
  "api": 1,
  "name": "Akbo",
  "version": "akbo_core <version>",
  "extensions": [".akbo", ".mml", ".mid", ".midi"],
  "entry": "player.js"
}
```

* The board serves each folder at `/players/{folder}/`. It reads the `player.json` files again when a page asks for them, so a player can be installed or replaced while the board runs. A folder with a mistake in it is left out, and the board's log says why at startup.
* The folder's name may have `a-z`, `0-9`, `-` and `_`. Names that begin with a dot are ignored, so copy a new version to such a name first and rename it when it is complete.
* `entry` is a `.js` file in the folder itself, and the extensions are lowercase. Only files that the board can't show by itself go to a player, so it can't take over `.wav`.
* `player.js` must find its other files relative to `import.meta.url`.
* The player must work offline and load nothing from the internet.
* **A player isn't part of Ilgampan.** Its own project builds it and copies it into the data folder. The board works without any, and then offers such files as downloads.
* A player runs with full access to the board, so install only players you trust.

---

## 3. JavaScript Interface

```ts
export function mount(
  element: HTMLElement,
  file: { name: string; bytes: ArrayBuffer }
): Promise<Player>;

interface Player {
  play(): Promise<void>;
  pause(): void;
  seek(seconds: number): void | Promise<void>; // May resolve when the new place is ready to be heard
  readonly currentTime: number;   // What is heard now, in seconds
  readonly duration: number;      // Seconds
  readonly paused: boolean;
  readonly warnings: string[];    // For example, a missing instrument
  onchange: (() => void) | null;  // Play, pause, seek or end
  readonly failed?: boolean;      // True if it broke off and can't go on
  destroy(): void;                // Stops sound and frees everything
}
```

* The **board** draws play, pause, the seek bar and the timestamp button, so every media type works the same way.
* The **player** may use `element` for extras, such as muting parts. It can also leave it empty.
* `mount` rejects with a readable message if the file can't be played.
* `mount` never starts playback by itself.

---

## 4. Suggested Design for Akbo

This is how Akbo is built. Another player may do it differently.

* Compile `core/` with Emscripten, plus a small binding outside `core/`, so `core/` stays free of browser code.
* Embed `banks/` in the build.
* Run the synthesiser in a **Web Worker**, which renders a little ahead and sends blocks to an `AudioWorklet`. `Transport::update()` can take 0.1 to 0.2 s, so it must not run on the audio thread.
* Create the `AudioContext` only at the first `play()`, since an issue can have many players.
* Send blocks as messages. This avoids shared memory, which would need special security headers from the board.
* After a seek, throw away blocks that are already queued.
* Report the time that is **heard**, not the time already rendered.
* Use the same defaults as `mmlsynth`, including a fixed variation, so a timestamp always points to the same moment.

---

## 5. Acceptance Checks

AkboPlayer's `tools/tests/test_web.py` runs these in a hidden browser, with the board's security header.

* [x] Plays one `.akbo`, one `.mml` and one `.mid` file in the board with no internet connection.
* [x] Its output matches an `mmlsynth` WAV of the same file, engine and banks: same length, and note starts within 10 ms.
* [x] A dense piece plays for three minutes without gaps.
* [x] Seeking to a timestamp twice lands on the same moment.
* [x] A missing instrument appears in `warnings`, rather than playing as silence.
* [x] After `destroy()`, sound stops and the worker ends.
