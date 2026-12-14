package manager

import (
	"os/exec"
	"sync"
	"time"

	"taskmaster/config"
)

type Process struct {
	Name  				string
	Index 				int
	Cfg   				config.ProgramConfig

	policy   		config.RestartPolicy
	stopRequested	bool

	mutex     			sync.Mutex
	cmd       			*exec.Cmd
	state     			State
	pid       			int
	startedAt 			time.Time
	exitCode  			int
	done      			chan struct{}
	startRetryCount 	int
	backoffCancel		chan struct{}
}

func newProcesses(name string, cfg config.ProgramConfig) ([]*Process, error) {
	numprocs := max(cfg.NumProcs, 1)

	processes := make([]*Process, 0, numprocs)
	for i := 0; i < numprocs; i++ {
		processes = append(processes, &Process{
			Name:  processName(name, i, numprocs),
			Index: i,
			Cfg:   cfg,
			policy: cfg.AutoRestart,
			stopRequested: false,
			state: Stopped,
			startRetryCount: 0,
		})
	}

	return processes, nil
}

func (p *Process) Start() error {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	
	if p.state == Running || p.state == Starting || p.state == Backoff || p.state == Stopping {
		return nil
	}

	p.startRetryCount = 0
	p.stopRequested = false
	
	err := p.attemptStartLocked()
	if err != nil {
		return err
	}

	return nil
}

func (p *Process) Status() ProcessStatus {
	p.mutex.Lock()
	defer p.mutex.Unlock()

	uptime := time.Duration(0)
	if p.state == Running {
		uptime = time.Since(p.startedAt)
	}

	return ProcessStatus{
		Name:   p.Name,
		State:  p.state,
		PID:    p.pid,
		Uptime: uptime,
	}
}
