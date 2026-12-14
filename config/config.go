package config

type ProgramConfig struct {
	Name          string            `yaml:"-"`
	Cmd           string            `yaml:"cmd"`
	NumProcs      int               `yaml:"numprocs"`
	Umask         int               `yaml:"umask"`
	WorkingDir    string            `yaml:"workingdir"`
	AutoStart     bool              `yaml:"autostart"`
	AutoRestart   RestartPolicy     `yaml:"autorestart"` // "always" | "never" | "unexpected"
	ExitCodes     []int             `yaml:"exitcodes"`
	StartSecs     int               `yaml:"startsecs"` // secondes
	StartRetries  int               `yaml:"startretries"`
	StopSignal    StopSignal        `yaml:"stopsignal"`
	StopWaitSecs  int               `yaml:"stopwaitsecs"` // stopwaitsecs
	StdoutLogfile string            `yaml:"stdout_logfile"`
	StderrLogfile string            `yaml:"stderr_logfile"`
	Env           map[string]string `yaml:"env"`
}

type rawProgram struct {
	Cmd           *string            `yaml:"cmd"`
	NumProcs      *int               `yaml:"numprocs"`
	Umask         *int               `yaml:"umask"`
	WorkingDir    *string            `yaml:"workingdir"`
	AutoStart     *bool              `yaml:"autostart"`
	AutoRestart   *RestartPolicy     `yaml:"autorestart"` 
	ExitCodes     []int              `yaml:"exitcodes"`
	StartSecs     *int               `yaml:"startsecs"`
	StartRetries  *int               `yaml:"startretries"`
	StopSignal    *StopSignal        `yaml:"stopsignal"`
	StopWaitSecs  *int               `yaml:"stopwaitsecs"`
	StdoutLogfile *string            `yaml:"stdout_logfile"`
	StderrLogfile *string            `yaml:"stderr_logfile"`
	Env           map[string]string  `yaml:"env"`
}

type RestartPolicy string
type StopSignal string
Restart
const (
	RestartAlways RestartPolicy = "always"
	RestartNever RestartPolicy = "never"
	RestartUnexpected RestartPolicy = "unexpected"
)

const (
	SigTerm StopSignal = "TERM"
	SigInt StopSignal = "INT"
	SigQuit	StopSignal = "QUIT"
	SigKill	StopSignal = "KILL"
	SigUsr1	StopSignal = "USR1"
	SigUsr2	StopSignal = "USR2"
	SigHup	StopSignal = "HUP"
)

func (r RestartPolicy) Valid() bool{
	switch r {
		case RestartAlways, RestartNever, RestartUnexpected:
			return true
		default:
			return false
	}
}

func (s StopSignal) Valid() bool{
	switch s {
		case SigHup, SigInt, SigKill, SigQuit, SigTerm, SigUsr1, SigUsr2:
			return true
		default:
			return false
	}
}

type fileConfig struct {
	Programs map[string]rawProgram 	 `yaml:"programs"`
}

func defaultConfig(name string) ProgramConfig {
	var conf ProgramConfig
	conf.Cmd = ""
	conf.Name = name
	conf.NumProcs = 1
	conf.Umask = -1
	conf.WorkingDir = ""
	conf.AutoStart = true 
	conf.AutoRestart = "unexpected"
	conf.ExitCodes = []int{0}
	conf.StartSecs = 1
	conf.StartRetries = 3
	conf.StopSignal = SigTerm
	conf.StopWaitSecs = 10
	conf.StderrLogfile = ""
	conf.StdoutLogfile = ""
	return conf
}

func override[T any](dst *T, src *T) {
	if src != nil {
		*dst = *src
	}
}

func (r rawProgram) toConfig(name string) ProgramConfig {
	conf := defaultConfig(name)	
	
	override(&conf.Cmd, r.Cmd)
	override(&conf.NumProcs, r.NumProcs)
	override(&conf.Umask, r.Umask)
	override(&conf.WorkingDir, r.WorkingDir)
	override(&conf.AutoStart, r.AutoStart)
	override(&conf.AutoRestart, r.AutoRestart)
	override(&conf.StartSecs, r.StartSecs)
	override(&conf.StartRetries, r.StartRetries)
	override(&conf.StopSignal, r.StopSignal)
	override(&conf.StopWaitSecs, r.StopWaitSecs)
	override(&conf.StderrLogfile, r.StderrLogfile)
	override(&conf.StdoutLogfile, r.StdoutLogfile)
	if r.ExitCodes != nil {conf.ExitCodes = r.ExitCodes}
	if r.Env != nil {conf.Env = r.Env}
	
	return conf
}