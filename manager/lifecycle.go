package manager

import (
	"time"
	"errors"
	"os/exec"
)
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

func waitCmd(cmd *exec.Cmd) (int, error) {
	err := cmd.Wait()
	if err == nil {
		return 0, nil
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), nil
	}

	return -1, err
}

func (p *Process) watchCmd(cmd *exec.Cmd, done chan struct{}) {
	defer close(done)

	exitCode, err := waitCmd(cmd)
	if err != nil {
		// log the error
	}
	
	p.mutex.Lock()
	if p.cmd != cmd {
		// log the error
		
		p.mutex.Unlock()
		return
	}
	
	wasStarting := p.state == Starting
	var restart bool

	if p.stopRequested {
		p.setStateLocked(Stopped)
	} else if wasStarting && !p.stopRequested {
		p.handleStartFailureLocked()
	} else {
		restart = shouldRestart(p.policy, exitCode, p.Cfg.ExitCodes)
		p.setStateLocked(Exited)
	}

	p.exitCode = exitCode
	p.pid = 0

	p.mutex.Unlock()

	if restart {
		go func() {
    		if err := p.Start(); err != nil {
        		// log: restart failed
    		}
		}()
	}
}

func (p *Process) promoteToRunning(cmd *exec.Cmd, done chan struct{}, deadline time.Duration) {
	timer := time.NewTimer(deadline)
	defer timer.Stop()

	
	select {
		case <-timer.C:
			p.mutex.Lock()
			if p.cmd == cmd && p.state == Starting {
				p.startRetryCount = 0
				p.setStateLocked(Running)
			}
			p.mutex.Unlock()
		case  <-done:
			return
	}
}