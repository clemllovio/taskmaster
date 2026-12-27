package config

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

func (c ProgramConfig) Format() string {
	orDefault := func(s, def string) string {
		if s == "" {
			return def
		}
		return s
	}
	umask := "inherited"
	if c.Umask >= 0 {
		umask = fmt.Sprintf("%04o", c.Umask)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "%s:\n", c.Name)
	fmt.Fprintf(&b, "  cmd:            %s\n", c.Cmd)
	fmt.Fprintf(&b, "  numprocs:       %d\n", c.NumProcs)
	fmt.Fprintf(&b, "  umask:          %s\n", umask)
	fmt.Fprintf(&b, "  workingdir:     %s\n", orDefault(c.WorkingDir, "(inherited)"))
	fmt.Fprintf(&b, "  autostart:      %t\n", c.AutoStart)
	fmt.Fprintf(&b, "  autorestart:    %s\n", c.AutoRestart)
	fmt.Fprintf(&b, "  exitcodes:      %v\n", c.ExitCodes)
	fmt.Fprintf(&b, "  startsecs:      %d\n", c.StartSecs)
	fmt.Fprintf(&b, "  startretries:   %d\n", c.StartRetries)
	fmt.Fprintf(&b, "  stopsignal:     %s\n", c.StopSignal)
	fmt.Fprintf(&b, "  stopwaitsecs:   %d\n", c.StopWaitSecs)
	fmt.Fprintf(&b, "  stdout_logfile: %s\n", orDefault(c.StdoutLogfile, "(none)"))
	fmt.Fprintf(&b, "  stderr_logfile: %s\n", orDefault(c.StderrLogfile, "(none)"))
	if len(c.Env) == 0 {
		b.WriteString("  env:            (none)\n")
	} else {
		b.WriteString("  env:\n")
		for _, k := range slices.Sorted(maps.Keys(c.Env)) {
			fmt.Fprintf(&b, "    %s=%s\n", k, c.Env[k])
		}
	}
	return b.String()
}