package manager

import (
	"errors"
	
	"taskmaster/cmdline"
)

var (
	errEmptyCmd          = cmdline.ErrEmptyCmd
	errTrailingBackslash = cmdline.ErrTrailingBackslash
	errUnclosedQuote     = cmdline.ErrUnclosedQuote
	errInvalidUmask      = errors.New("invalid umask value")
	errInvalidStartState = errors.New("cannot start from current state")

	ErrNoSuchProgram  = errors.New("no such program")
	ErrNoSuchProcess  = errors.New("no such process")
	ErrAlreadyRunning = errors.New("already running")
	ErrStopping       = errors.New("is stopping")
	ErrNotRunning     = errors.New("not running")
)
