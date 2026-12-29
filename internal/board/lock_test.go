package board

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (e *env) openSecond() (*Board, error) {
	return Open(e.t.Context(), Config{DB: e.d, Events: e.hub, DataDir: e.dataDir, MaxFileBytes: testLimit, Now: e.clock})
}

func (e *env) wantLocked() {
	e.t.Helper()
	start := time.Now()
	b, err := e.openSecond()
	if err == nil {
		b.Close()
	}
	wantErr(e.t, err, KindConflict, "Another copy of the board is already using the data folder "+e.dataDir)
	if d := time.Since(start); d > time.Second {
		e.t.Errorf("waited %v", d)
	}
}

func TestOneBoardPerDataFolder(t *testing.T) {
	e := newEnv(t)
	e.draft(e.issue().ID, "a.png")
	e.advance(2 * draftLifetime)
	e.plant(tempName) // As if an upload were running
	e.plant(`1\9.wav`)
	before := e.tree()

	// Twice, because a refused board must not release the lock of the first.
	e.wantLocked()
	e.wantLocked()
	e.wantTree(before...)
	e.wantOrphans()
	if err := os.Remove(filepath.Join(e.dataDir, "board.lock")); err == nil {
		t.Error("the lock file could be deleted while in use")
	}

	if err := e.Board.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := e.openSecond()
	if err != nil {
		t.Fatal(err)
	}
	e.Board = second
	e.wantTree()
}

// A failed start must not keep the folder locked.
func TestFailedOpenReleasesTheLock(t *testing.T) {
	e := newEnv(t)
	e.Board.Close()
	e.exec(`ALTER TABLE attachments RENAME TO hidden`)
	if _, err := e.openSecond(); err == nil {
		t.Fatal("no error")
	}
	e.exec(`ALTER TABLE hidden RENAME TO attachments`)
	e.Board = nil
	e.reopen()
}

// The lock must not outlive a program that is killed.
func TestLockEndsWithTheProgram(t *testing.T) {
	const variable = "BOARD_TEST_LOCK"
	if path := os.Getenv(variable); path != "" { // The other program
		f, err := lockFile(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		os.Stdout.WriteString("locked\n")
		time.Sleep(time.Minute)
		return
	}

	e := newEnv(t)
	e.Board.Close()
	other := exec.Command(os.Args[0], "-test.run=^TestLockEndsWithTheProgram$")
	other.Env = append(os.Environ(), variable+"="+filepath.Join(e.dataDir, "board.lock"))
	out, err := other.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(out).ReadString('\n'); strings.TrimSpace(line) != "locked" {
		t.Fatalf("the other program said %q, %v", line, err)
	}
	e.wantLocked()

	other.Process.Kill()
	other.Wait()
	// Windows may take a moment to release it.
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		b, err := e.openSecond()
		if err == nil {
			e.Board = b
			return
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
	}
}
