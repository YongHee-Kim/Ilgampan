//go:build !windows

package board

import (
	"errors"
	"os"
)

// The board only supports Windows. These exist so that the package compiles
// elsewhere, where Open fails.

var errLocked = errors.New("locked by another program")

func lockFile(string) (*os.File, error) { return nil, errors.ErrUnsupported }

func isRemoteDrive(string) bool { return false }
