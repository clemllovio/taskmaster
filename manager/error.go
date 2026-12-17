package manager

import (
	"errors"
)

var (
	errEmptyCmd          = errors.New("empty command")
	errTrailingBackslash = errors.New("trailing backslash")
	errUnclosedQuote     = errors.New("unclosed quote")
	errInvalidStartState = errors.New("cannot start from current state")
	ErrNoSuchProgram 	 = errors.New("no such program")
	ErrNoSuchProcess 	 = errors.New("no such process")
	ErrAlreadyRunning 	 = errors.New("already running")
	ErrNotRunning     	 = errors.New("not running")
)
