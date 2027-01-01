package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"ilgampan/internal/board"
)

// wakeTimeout is how long Orca may take to accept a message.
const wakeTimeout = 30 * time.Second

// wakeFailed tells the user that an agent doesn't know about their answer. The
// desktop window replaces it with a Windows notification.
var wakeFailed = func(reviewNotice) error { return nil }

// wakeAgent tells the session that asked for the review, and no other, that the
// user has answered. If that fails, nothing else is started: the issue is in the
// inbox anyway.
func wakeAgent(a board.Answered, send func(ctx context.Context, session, message string) error, failed func(reviewNotice) error) {
	ctx, cancel := context.WithTimeout(context.Background(), wakeTimeout)
	defer cancel()
	err := send(ctx, a.SessionID, wakeMessage(a))
	if err == nil {
		log.Printf("Woke the agent of %s #%d.", a.ProjectSlug, a.IssueNumber)
		return
	}
	log.Printf("Waking the agent of %s #%d: %v", a.ProjectSlug, a.IssueNumber, err)
	if err := failed(reviewNotice{
		Title:     fmt.Sprintf("Agent not woken · %s #%d", a.ProjectSlug, a.IssueNumber),
		Body:      "Your answer is saved and waits in the agents' inbox.",
		LaunchURI: fmt.Sprintf("ilgampan://issues/%s/%d", a.ProjectSlug, a.IssueNumber),
	}); err != nil {
		log.Printf("Sending notification: %v", err)
	}
}

// wakeMessage only names the issue, because the agent reads the answer on the
// board. It has no text that anyone typed, which could pass for an instruction.
func wakeMessage(a board.Answered) string {
	return fmt.Sprintf("Ilgampan: the user answered your review of %s #%d.", a.ProjectSlug, a.IssueNumber)
}

// sendToOrca queues a message in an Orca chat, behind its current turn.
func sendToOrca(ctx context.Context, session, message string) error {
	orca, err := findOrca()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, orca, "agent", "send", session, message, "--json")
	cmd.Env = withoutOrca(os.Environ())
	const createNoWindow = 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	cmd.WaitDelay = time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return orcaError(err, stdout.Bytes(), stderr.String())
	}
	return nil
}

// orcaError adds what Orca says about a failure.
func orcaError(err error, stdout []byte, stderr string) error {
	var answer struct {
		Error struct{ Message string }
	}
	if json.Unmarshal(stdout, &answer) == nil && answer.Error.Message != "" {
		return fmt.Errorf("%w: %s", err, answer.Error.Message)
	}
	if stderr = strings.TrimSpace(stderr); stderr != "" {
		return fmt.Errorf("%w: %s", err, stderr)
	}
	return err
}

// findOrca looks where Orca installs itself too, because the board may have
// been started with an older PATH.
func findOrca() (string, error) {
	if path, err := exec.LookPath("orca.exe"); err == nil {
		return path, nil
	}
	path := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "orca", "resources", "bin", "orca.exe")
	if _, err := os.Stat(path); err != nil || !filepath.IsAbs(path) {
		return "", errors.New("Orca isn't installed")
	}
	return path, nil
}

// withoutOrca removes Orca's own variables. If the board was started from an
// agent's terminal, Orca would take that agent for the sender, or look for the
// session on another computer.
func withoutOrca(env []string) []string {
	var kept []string
	for _, v := range env {
		if !strings.HasPrefix(strings.ToUpper(v), "ORCA_") {
			kept = append(kept, v)
		}
	}
	return kept
}
