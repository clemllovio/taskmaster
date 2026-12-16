package manager

import (
	"errors"
)

var (
	errEmptyCmd          = errors.New("empty command")
	errTrailingBackslash = errors.New("trailing backslash")
	errUnclosedQuote     = errors.New("unclosed quote")
	errInvalidStartState = errors.New("cannot start from current state")
	errUnknownProgram 	 = errors.New("unknown program")
	errAlreadyRunning 	 = errors.New("already running")
	errNotRunning     	 = errors.New("not running")
)
