package manager

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"taskmaster/config"
)

var umaskMutex sync.Mutex

func buildCmd(cfg config.ProgramConfig) (*exec.Cmd, error) {
	prog, args, err := splitCmd(cfg.Cmd)
	if err != nil {
		return nil, err
	}

	cmd := exec.Command(prog, args...)

	if cfg.WorkingDir != "" {
		cmd.Dir = cfg.WorkingDir
	}

	if len(cfg.Env) > 0 {
		cmd.Env = os.Environ()
		for k, v := range cfg.Env {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}

	return cmd, nil
}

func openLogFile(path string) (*os.File, error) {
	if path == "" {
		return nil, nil
	}
	return os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0666)
}

func closeLogFile(file *os.File) {
	// var err error

	if file != nil {
		file.Close()
		// log the error
	}
}

func buildAndStartCmd(cfg config.ProgramConfig) (*exec.Cmd, error) {
	cmd, err := buildCmd(cfg)
	if err != nil {
		return nil, err
	}

	umaskMutex.Lock()
	defer umaskMutex.Unlock()

	if cfg.Umask >= 0 {
		if cfg.Umask > 0o777 {
			return nil, fmt.Errorf("invalid umask value: %04o", cfg.Umask)
		}
		oldUmask := syscall.Umask(cfg.Umask)
		defer syscall.Umask(oldUmask)
	}

	stdout, err := openLogFile(cfg.StdoutLogfile)
	if err != nil {
		return nil, err
	}
	defer closeLogFile(stdout)

	stderr, err := openLogFile(cfg.StderrLogfile)
	if err != nil {
		return nil, err
	}
	defer closeLogFile(stderr)

	if stdout != nil {
		cmd.Stdout = stdout
	}
	if stderr != nil {
		cmd.Stderr = stderr
	}

	if err := cmd.Start(); err != nil {
		return nil, err
	}

	return cmd, nil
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
