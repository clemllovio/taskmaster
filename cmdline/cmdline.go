package cmdline

import (
	"errors"
	"strings"
)

var (
	ErrEmptyCmd             = errors.New("empty command")
	ErrTrailingBackslash = errors.New("trailing backslash")
	ErrUnclosedQuote     = errors.New("unclosed quote")
)

type quoteState int

const (
	stateNormal quoteState = iota
	stateSingle
	stateDouble
)

func Split(cmd string) (string, []string, error) {
	runes := []rune(cmd)
	var splittedCmd []string
	var currentWord strings.Builder
	inWord := false
	state := stateNormal

	addWord := func() {
		if inWord {
			splittedCmd = append(splittedCmd, currentWord.String())
			currentWord.Reset()
			inWord = false
		}
	}

	for i := 0; i < len(runes); i++ {
		r := runes[i]

		switch state {
		case stateNormal:
			switch r {
			case ' ', '\t', '\n':
				addWord()
			case '\'':
				state = stateSingle
				inWord = true
			case '"':
				state = stateDouble
				inWord = true
			case '\\':
				if i+1 >= len(runes) {
					return "", nil, ErrTrailingBackslash
				}
				i++
				currentWord.WriteRune(runes[i])
				inWord = true
			default:
				currentWord.WriteRune(r)
				inWord = true
			}

		case stateSingle:
			if r == '\'' {
				state = stateNormal
			} else {
				currentWord.WriteRune(r)
			}

		case stateDouble:
			switch {
			case r == '"':
				state = stateNormal
			case r == '\\' && i+1 < len(runes) && (runes[i+1] == '"' || runes[i+1] == '\\'):
				i++
				currentWord.WriteRune(runes[i])
			default:
				currentWord.WriteRune(r)
			}
		}
	}

	if state != stateNormal {
		return "", nil, ErrUnclosedQuote
	}
	addWord()

	if len(splittedCmd) == 0 || splittedCmd[0] == "" {
		return "", nil, ErrEmptyCmd
	}

	return splittedCmd[0], splittedCmd[1:], nil
}