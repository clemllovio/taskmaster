package config

import (
	"fmt"
	"strings"
	"errors"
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

	addErr := func(program, field, msg string) {
		errs = append(errs, &ValidationError{
			Program: program,
			Field:   field,
			Reason: msg,
		})
	}
	if len(strings.TrimSpace(c.Cmd)) < 1 {
		addErr(c.Name, "cmd", "cannot be empty")
	} 
	if c.NumProcs < 1 {
		addErr(c.Name, "numprocs", "must have at least one process")
	}
	if c.Umask != -1 && (c.Umask < 0 || c.Umask > 0o777) {
		addErr(c.Name, "umask", "must be between 0 and 0o777 or equal to -1")
	}
	if c.AutoRestart.Valid() != true {
		addErr(c.Name, "autorestart", "must be always, never or unexpected")
	} 
	if len(c.ExitCodes) <= 0 {
		addErr(c.Name, "exitcodes", "must contain at least one code")
	}
	for code := range c.ExitCodes {
		if c.ExitCodes[code] < 0 || c.ExitCodes[code] > 255 {addErr(c.Name, "exitcodes", "must be between 0 and 255")}
	}
	if c.StartSecs < 0 {
		addErr(c.Name, "startsecs", "must be a positive value")
	}
	if c.StartRetries < 0 {
		addErr(c.Name, "startretries", "must be a positive value")
	}
	if c.StopSignal.Valid() != true {
		addErr(c.Name, "stopsignal", "must be INT, TERM, HUP, USR1, USR2, QUIT, KILL")
	}
	if c.StopWaitSecs <= 0 {
		addErr(c.Name, "stopwaitsecs", "must be above 0")		
	}
	return errors.Join(errs...)
}