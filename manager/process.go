package manager

import (
	"os"
	"os/exec"
	"sync"
	"time"
	"errors"
	"syscall"
	"fmt"

	"taskmaster/config"
	"taskmaster/logger"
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
	stopSignal			syscall.Signal
	log          		*logger.Logger
}

var stopSignals = map[config.StopSignal]syscall.Signal{
	config.SigTerm: syscall.SIGTERM,
	config.SigInt:  syscall.SIGINT,
	config.SigQuit: syscall.SIGQUIT,
	config.SigKill: syscall.SIGKILL,
	config.SigUsr1: syscall.SIGUSR1,
	config.SigUsr2: syscall.SIGUSR2,
	config.SigHup:  syscall.SIGHUP,
}

func newProcesses(name string, cfg config.ProgramConfig, log *logger.Logger) ([]*Process, error) {
	numprocs := max(cfg.NumProcs, 1)
	sig := stopSignals[cfg.StopSignal]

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
			stopSignal: sig,
			log:		log,
		})
	}

	return processes, nil
}

func (p *Process) Start() error {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	
	if p.state == Running || p.state == Starting || p.state == Backoff || p.state == Stopping {
		return ErrAlreadyRunning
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


func (p *Process) Stop() error  {
	p.mutex.Lock()

	switch p.state {
	case Stopped, Exited, Fatal:
		p.mutex.Unlock()
		return ErrNotRunning
	case Backoff:
		p.cancelBackoffLocked()
		p.setStateLocked(Stopped)
		p.mutex.Unlock()
		return nil
	case Stopping:
		done := p.done
		p.mutex.Unlock()
		<-done
		return nil
	}

	p.setStateLocked(Stopping)
	p.stopRequested = true

	done := p.done
	sig := p.stopSignal
	cmdProcess := p.cmd.Process

	p.mutex.Unlock()

	if err := cmdProcess.Signal(sig); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return fmt.Errorf("%s: %w", p.Name, err)
	}

	timer := time.NewTimer(time.Duration(p.Cfg.StopWaitSecs)*time.Second)
	defer timer.Stop()

	select {
	case <-timer.C :
		if err := cmdProcess.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return fmt.Errorf("%s: %w", p.Name, err)
		}
		<-done
		return nil
	case <-done :
		return nil
	}
	return errors.New("not implemented") 
}