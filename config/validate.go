package config

import (
	"fmt"
	"errors"

	"taskmaster/cmdline"
)

type ValidationError struct{
	Program 	string
	Field 		string
	Reason		string
}

func (v *ValidationError) Error() string {
	return fmt.Sprintf("program %q: %s: %s", v.Program, v.Field, v.Reason)
}

func (c ProgramConfig) Validate() error {
	var errs []error

	addErr := func(field, reason string) {
		errs = append(errs, &ValidationError{
			Program: c.Name,
			Field:   field,
			Reason:  reason,
		})
	}

	if _, _, err := cmdline.Split(c.Cmd); err != nil {
		addErr("cmd", "must not be empty")
	}
	if c.NumProcs < 1 {
		addErr("numprocs", fmt.Sprintf("must be >= 1, got %d", c.NumProcs))
	}
	if c.Umask != -1 && (c.Umask < 0 || c.Umask > 0o777) {
		addErr("umask", fmt.Sprintf("must be an octal value between 000 and 777, got %o", c.Umask))
	}
	if !c.AutoRestart.Valid() {
		addErr("autorestart", fmt.Sprintf("invalid value %q (expected always, never or unexpected)", c.AutoRestart))
	}
	if len(c.ExitCodes) == 0 {
		addErr("exitcodes", "must contain at least one exit code")
	}
	for _, code := range c.ExitCodes {
		if code < 0 || code > 255 {
			addErr("exitcodes", fmt.Sprintf("exit code %d out of range (0-255)", code))
		}
	}
	if c.StartSecs < 0 {
		addErr("startsecs", fmt.Sprintf("must be >= 0, got %d", c.StartSecs))
	}
	if c.StartRetries < 0 {
		addErr("startretries", fmt.Sprintf("must be >= 0, got %d", c.StartRetries))
	}
	if !c.StopSignal.Valid() {
		addErr("stopsignal", fmt.Sprintf("unknown signal %q (expected TERM, INT, QUIT, KILL, USR1, USR2 or HUP)", c.StopSignal))
	}
	if c.StopWaitSecs <= 0 {
		addErr("stopwaitsecs", fmt.Sprintf("must be > 0, got %d", c.StopWaitSecs))
	}

	return errors.Join(errs...)
}