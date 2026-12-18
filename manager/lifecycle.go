package manager

import (
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"time"
)

func isPermanentStartError(err error) bool {
	return errors.Is(err, errEmptyCmd) ||
		errors.Is(err, errTrailingBackslash) ||
		errors.Is(err, errUnclosedQuote) ||
		errors.Is(err, errInvalidUmask)
}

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
		p.log.Warn("%s: failed to start: %v", p.Name, err)
		if isPermanentStartError(err) {
			p.startRetryCount++
			p.setStateLocked(Fatal)
		} else {
			p.handleStartFailureLocked()
		}
		return err
	}

	p.done = make(chan struct{})
	p.cmd = cmd
	p.pid = cmd.Process.Pid
	p.log.Info("%s: started (pid %d)", p.Name, p.pid)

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
		p.log.Warn("%s: wait failed: %v", p.Name, err)
	}

	p.mutex.Lock()
	defer p.mutex.Unlock()

	if p.cmd != cmd {
		p.log.Debug("%s: ignoring exit of superseded run (pid %d)", p.Name, cmd.Process.Pid)
		return
	}

	wasStarting := p.state == Starting
	restart := false

	p.exitCode = exitCode
	p.pid = 0

	if p.stopRequested {
		p.log.Info("%s: stopped (exit code %d)", p.Name, exitCode)
		p.setStateLocked(Stopped)
	} else if wasStarting {
		p.log.Warn("%s: exited before startsecs (exit code %d)", p.Name, exitCode)
		p.handleStartFailureLocked()
	} else {
		if isExpected(exitCode, p.Cfg.ExitCodes) {
			p.log.Info("%s: exited (exit code %d)", p.Name, exitCode)
		} else {
			p.log.Warn("%s: exited unexpectedly (exit code %d)", p.Name, exitCode)
		}
		restart = shouldRestart(p.policy, exitCode, p.Cfg.ExitCodes)
		p.setStateLocked(Exited)
	}

	if restart {
		p.log.Info("%s: autorestart (policy %s)", p.Name, p.policy)
		p.startRetryCount = 0

		_ = p.attemptStartLocked()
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
			p.log.Info("%s: running (stable after %ds)", p.Name, p.Cfg.StartSecs)
			p.setStateLocked(Running)
		}
		p.mutex.Unlock()
	case <-done:
		return
	}
}
