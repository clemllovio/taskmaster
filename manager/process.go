package manager

import (
	"os/exec"
	// "fmt"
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

	// policy, err := ParseRestartPolicy(cfg.AutoRestart)
    // if err != nil {
    //     return nil, fmt.Errorf("program %q: %w", name, err)
    // }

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

func canTransition(current, next State) bool {
    switch current {
    case Stopped:
        return next == Starting || next == Backoff || next == Fatal

    case Starting:
        return next == Running || next == Backoff || next == Fatal ||
            next == Stopping || next == Stopped || next == Exited

    case Running:
        return next == Stopping || next == Stopped || next == Exited

    case Backoff:
        return next == Starting || next == Backoff || next == Fatal ||
            next == Stopping || next == Stopped

    case Stopping:
        return next == Stopped || next == Exited

	case Exited:
        return next == Starting || next == Backoff || next == Fatal

    case Fatal:
        return next == Starting || next == Backoff || next == Fatal

    default:
        return false
    }
}

func (p *Process) setStateLocked(nextState State) bool {
	if !canTransition(p.state, nextState) {
		return false
	}

	p.state = nextState
	return true
}

// Call this function with the mutex already locked
func (p *Process) attemptStartLocked() error {
	cmd, err := buildAndStartCmd(p.Cfg)
	if err != nil {
		p.cmd = nil
		p.pid = 0
		p.handleStartFailureLocked()
		return err	
	}

	p.done = make(chan struct{})
	p.cmd = cmd
	p.pid = cmd.Process.Pid
	p.startedAt = time.Now()
	p.exitCode = 0
	p.setStateLocked(Starting)

	if p.Cfg.StartSecs <= 0 {
		p.startRetryCount = 0
    	p.setStateLocked(Running)
	} else {
    	go p.promoteToRunning(cmd, p.done, time.Duration(p.Cfg.StartSecs)*time.Second)
	}
	
	go p.watchCmd(cmd, p.done)

	return nil
}

var backoffDelay = func(retry int) time.Duration {
    return time.Duration(retry) * time.Second
}

func (p *Process) handleStartFailureLocked() {
	p.startRetryCount++
	if p.startRetryCount <= p.Cfg.StartRetries {
		cancel := make(chan struct{})
		p.backoffCancel = cancel
		p.setStateLocked(Backoff)

		delay := backoffDelay(p.startRetryCount)
        go p.backoff(cancel, delay)
	} else {
		p.setStateLocked(Fatal)
	}
}

func (p *Process) backoff(cancel chan struct{}, delay time.Duration) {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-timer.C:
		p.mutex.Lock()
		if p.backoffCancel == cancel && p.state == Backoff {
			p.backoffCancel = nil
			err := p.attemptStartLocked()
			if err != nil {
				//log 
	
			}
		}
		p.mutex.Unlock()
	case <-cancel:
		return
	}
}

// func (p *Process) SetState(nextState State) bool {
// 	p.mutex.Lock()
// 	defer p.mutex.Unlock()


// 	if !canTransition(p.state, nextState) {
// 		return false
// 	}

// 	p.state = nextState
// 	return true
// }