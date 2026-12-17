package config

import (
	"maps"
	"slices"
)

func (c ProgramConfig) Equal(other ProgramConfig) bool {
	if c.AutoRestart != other.AutoRestart {return false}
	if c.AutoStart != other.AutoStart {return false}
	if c.Cmd != other.Cmd {return false}
	if !maps.Equal(c.Env, other.Env) {return false}
	if c.Name != other.Name {return false}
	if c.NumProcs != other.NumProcs {return false}
	if c.StartRetries != other.StartRetries {return false}
	if c.StartSecs != other.StartSecs {return false}
	if c.StderrLogfile != other.StderrLogfile {return false}
	if c.StdoutLogfile != other.StdoutLogfile {return false}
	if c.StopSignal != other.StopSignal {return false}
	if c.Umask != other.Umask {return false}
	if c.WorkingDir != other.WorkingDir {return false}
	if c.StopWaitSecs != other.StopWaitSecs {return false}
	if !slices.Equal(c.ExitCodes, other.ExitCodes) {return false}
	return true
}