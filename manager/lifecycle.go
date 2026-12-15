package manager

import (
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"time"
)

// Call this function with the mutex already locked
func (p *Process) attemptStartLocked() error {
	if !slices.Contains([]State{Stopped, Exited, Fatal, Backoff}, p.state) {
		return fmt.Errorf("%w: %v", errInvalidStartState, p.state)
	}

	p.cancelBackoffLocked()
	p.setStateLocked(Starting)

	cmd, err := buildAndStartCmd(p.Cfg)
	if err == nil && (cmd == nil || cmd.Process == nil) {
		err = errors.New("command started without a process")
	}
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
	defer p.mutex.Unlock()

	if p.cmd != cmd {
		// log the error
		return
	}

	wasStarting := p.state == Starting
	restart := false

	p.exitCode = exitCode
	p.pid = 0

	if p.stopRequested {
		p.setStateLocked(Stopped)
	} else if wasStarting {
		p.handleStartFailureLocked()
	} else {
		restart = shouldRestart(p.policy, exitCode, p.Cfg.ExitCodes)
		p.setStateLocked(Exited)
	}

	if restart {
		p.startRetryCount = 0

		if err := p.attemptStartLocked(); err != nil {
			// log: restart failed
		}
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
	case <-done:
		return
	}
}
