package config

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"slices"
	"errors"

	"taskmaster/cmdline"
)

type Severity int

const (
	Warn Severity = iota
	Error
)

const (
	wOK = 0x2
	xOK = 0x1
)

func (s Severity) String() string {
	if s == Error {
		return "ERROR"
	}
	return "WARNING"
}

type Issue struct {
	Severity	Severity
	Program		string
	Field		string
	Reason		string
}

var suspiciousUmasks = []int{22, 27, 77, 177, 277, 377}

func (i Issue) String() string {
	return fmt.Sprintf("[%s] %s: (%s) %s", i.Severity, i.Program, i.Field, i.Reason)
}

func HasErrors(issues []Issue) bool {
	for _, issue := range issues {
		if issue.Severity == Error {
			return true
		}
	}
	return false
}

func Check(cfgs []ProgramConfig) []Issue {
	var issues []Issue

	add := func(severity Severity, program, field, reason string) {
			issues = append(issues, Issue{
				Severity: severity,
				Program:  program,
				Field:    field,
				Reason:   reason,
			})
	}

	for _, c := range cfgs {
		// checker working dir
		dirOK := true
		if c.WorkingDir != "" {
			if err := checkDir(c.WorkingDir); err != nil {
				add(Error, c.Name, "workingdir", err.Error())
				dirOK = false
			}
		}

		// checker executable
		if err := checkExecutable(c.Cmd, c.WorkingDir, dirOK); err != nil {
			add(Error, c.Name, "cmd", err.Error())
		}

		// checker logfile
		if err := checkLogfile(c.StdoutLogfile); err != nil {
			add(Error, c.Name, "stdout_logfile", err.Error())
		}
		if err := checkLogfile(c.StderrLogfile); err != nil {
			add(Error, c.Name, "stderr_logfile", err.Error())
		}


		// check umask
		if slices.Contains(suspiciousUmasks, c.Umask) {
			add(Warn, c.Name, "umask", fmt.Sprintf(
				"%d is read as decimal (= %03o in octal), did you mean 0%d?", c.Umask, c.Umask, c.Umask))
		}
	}

	return issues
}

func checkDir(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}

	if !info.IsDir() {
		return fmt.Errorf("path %s is not a directory", path)
	}

	return nil
}

func checkExecutable(command, workingDir string, dirOK bool) error {
	prog, _, err := cmdline.Split(command)
	if err != nil {
		return err
	}

	if strings.ContainsRune(prog, '/') && !filepath.IsAbs(prog) && workingDir != ""{
		if !dirOK {
			return nil
		}
		prog := filepath.Join(workingDir, prog)

		if !strings.ContainsRune(prog, '/') {
			prog = "./" + prog
		}
		
	}

	_, err = exec.LookPath(prog)

	return err
}

func checkLogfile(path string) error {
	info, err := os.Stat(path)

	if err == nil {
		if info.IsDir() {
			return fmt.Errorf("path %s is a directory", path)
		}
		if err := syscall.Access(path, wOK); err != nil {
			return fmt.Errorf("path %s is not writable: %w", path, err)
		}
		return nil
	}

	if !os.IsNotExist(err) {
		return err
	}

	dir := filepath.Dir(path)
	if err := checkDir(dir); err != nil {
		return err
	}
	if err := syscall.Access(dir, wOK|xOK); err != nil {
		return fmt.Errorf("directory %s is not writable: %w", dir, err)
	}

	return nil
}

func IssuesFromErrors(errs []error) []Issue {
	var issues []Issue
	var walk func(error)
	walk = func(err error) {
		if err == nil {
			return
		}
		if joined, ok := err.(interface{ Unwrap() []error }); ok {
			for _, inner := range joined.Unwrap() {
				walk(inner)
			}
			return
		}
		var ve *ValidationError
		if errors.As(err, &ve) {
			issues = append(issues, Issue{Error, ve.Program, ve.Field, ve.Reason})
			return
		}
		issues = append(issues, Issue{Severity: Error, Reason: err.Error()})
	}
	for _, err := range errs {
		walk(err)
	}
	return issues
}