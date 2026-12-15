package manager

import (
	"errors"
)

var (
	errEmptyCmd          = errors.New("empty command")
	errTrailingBackslash = errors.New("trailing backslash")
	errUnclosedQuote     = errors.New("unclosed quote")
	errNotRunning 		 = errors.New("not running")
	errInvalidStartState = errors.New("cannot start from current state")
)
