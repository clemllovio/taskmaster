package manager

import (
	"errors"
	"strings"
	"os/exec"
	"taskmaster/config"
)

var (
	errEmptyCmd          = errors.New("empty command")
	errTrailingBackslash = errors.New("trailing backslash")
	errUnclosedQuote     = errors.New("unclosed quote")
)

type quoteState int

const (
	stateNormal quoteState = iota
	stateSingle
	stateDouble
)

func splitCmd(cmd string) (string, []string, error) {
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
					return "", nil, errTrailingBackslash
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
		return "", nil, errUnclosedQuote
	}
	addWord()

	if len(splittedCmd) == 0 || splittedCmd[0] == "" {
		return "", nil, errEmptyCmd
	}

	return splittedCmd[0], splittedCmd[1:], nil
}

func buildCmd(cfg config.ProgramConfig) (*exec.Cmd, error) {
	prog, args, err := splitCmd(cfg.Cmd)
	if err != nil {
		return nil, err
	}

	cmd := exec.Command(prog, args...)
	
	if cfg.WorkingDir != "" {
		cmd.Dir = cfg.WorkingDir
	}

	if len(cfg.Env) > 0 {
		cmd.Env = append(os.Environ(), cfg.Env...)
	}

	return cmd, nil
}

func openLogFile(path string) (*os.File, error) {
	if path == "" {
		return nil, nil
	}
	return os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0666)
}

func closeLogFile(file *os.File) {
	var err error

	if file != nil {
		file.Close()
		// log the error
	}
}

func startCmd(cfg config.ProgramConfig) (*exec.Cmd, error) {
	cmd, err := buildCmd(cfg)
	if err != nil {
		return nil, err
	}

	stdout, err := openLogFile(cfg.StdoutLogfile)
	if err != nil {
		return nil, err
	}
	defer closeLogFile(stdout)
	
	stderr, err := openLogFile(cfg.StderrLogfile)
	if err != nil {
		return nil, err
	}
	defer closeLogFile(stderr)

	if stdout != nil {
		cmd.Stdout = stdout
	}
	if stderr != nil {
		cmd.Stderr = stderr
	}

	if err := cmd.Start(); err != nil {
		return nil, err
	}

	return cmd, nil
}

func waitCmd(cmd *exec.Cmd) (int,error) {
	err := cmd.Wait()
	if err == nil {
		return 0, nil
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), nil
	}

	return -1, err
}