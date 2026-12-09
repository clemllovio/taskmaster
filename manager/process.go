package manager

import (
	"os/exec"
	"sync"
	"time"

	"taskmaster/config"
)

type Process struct {
	Name  string
	Index int
	Cfg   config.ProgramConfig

	mutex     sync.Mutex
	cmd       *exec.Cmd
	state     State
	pid       int
	startTime time.Time
	exitCode  int
	done      chan struct{}
}

func newProcesses(name string, cfg config.ProgramConfig) []*Process {
	numprocs := max(cfg.NumProcs, 1)

	processes := make([]*Process, 0, numprocs)
	for i := 0; i < numprocs; i++ {
		processes = append(processes, &Process{
			Name:  processName(name, i, numprocs),
			Index: i,
			Cfg:   cfg,
			state: Stopped,
		})
	}

	return processes
}

func (p *Process) Start() error {
	p.mutex.Lock()
	defer p.mutex.Unlock()

	if p.state == Running || p.state == Starting {
		return nil
	}

	p.state = Starting
	cmd, err := launchCmd(p.Cfg)
	if err != nil {
		p.cmd = nil
		p.pid = 0
		p.state = Stopped
		return err
	}

	p.done = make(chan struct{})
	p.cmd = cmd
	p.pid = cmd.Process.Pid
	p.startTime = time.Now()
	p.state = Running

	go p.watchCmd(cmd, p.done)

	return nil
}

func (p *Process) Status() ProcessStatus {
	p.mutex.Lock()
	defer p.mutex.Unlock()

	uptime := time.Duration(0)
	if p.state == Running {
		uptime = time.Since(p.startTime)
	}

	return ProcessStatus{
		Name:   p.Name,
		State:  p.state,
		PID:    p.pid,
		Uptime: uptime,
	}
}
