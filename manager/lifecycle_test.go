package manager

import (
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"taskmaster/config"
)

func lifecycleWaitState(t *testing.T, p *Process, want State, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		p.mutex.Lock()
		got := p.state
		p.mutex.Unlock()
		if got == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}

	p.mutex.Lock()
	got := p.state
	p.mutex.Unlock()
	t.Fatalf("process state = %v; want %v", got, want)
}

func TestWaitCmd(t *testing.T) {
	t.Run("successful command", func(t *testing.T) {
		cmd := exec.Command("sh", "-c", "exit 0")
		if err := cmd.Start(); err != nil {
			t.Fatalf("command Start() returned an unexpected error: %v", err)
		}

		exitCode, err := waitCmd(cmd)
		if err != nil {
			t.Fatalf("waitCmd() returned an unexpected error: %v", err)
		}
		if exitCode != 0 {
			t.Errorf("waitCmd() exit code = %d; want 0", exitCode)
		}
	})

	t.Run("failed command", func(t *testing.T) {
		cmd := exec.Command("sh", "-c", "exit 7")
		if err := cmd.Start(); err != nil {
			t.Fatalf("command Start() returned an unexpected error: %v", err)
		}

		exitCode, err := waitCmd(cmd)
		if err != nil {
			t.Fatalf("waitCmd() returned an unexpected error: %v", err)
		}
		if exitCode != 7 {
			t.Errorf("waitCmd() exit code = %d; want 7", exitCode)
		}
	})

	t.Run("missing executable", func(t *testing.T) {
		cmd := exec.Command(filepath.Join(t.TempDir(), "missing"))

		exitCode, err := waitCmd(cmd)
		if err == nil {
			t.Fatal("waitCmd() returned no error for a missing executable")
		}
		if exitCode != -1 {
			t.Errorf("waitCmd() exit code = %d; want -1", exitCode)
		}
	})
}

func TestAttemptStartLocked(t *testing.T) {
	t.Run("starts immediately when start seconds is zero", func(t *testing.T) {
		p, err := newProcesses("test", config.ProgramConfig{
			Cmd:       "sleep 1",
			StartSecs: 0,
		})
		if err != nil {
			t.Fatalf("newProcesses() returned an unexpected error: %v", err)
		}

		process := p[0]
		process.mutex.Lock()
		err = process.attemptStartLocked()
		process.mutex.Unlock()
		if err != nil {
			t.Fatalf("attemptStartLocked() returned an unexpected error: %v", err)
		}

		lifecycleWaitState(t, process, Running, time.Second)
		process.mutex.Lock()
		if process.pid <= 0 {
			t.Errorf("attemptStartLocked() PID = %d; want a positive PID", process.pid)
		}
		process.mutex.Unlock()
	})

	t.Run("enters fatal state after start build failure", func(t *testing.T) {
		processes, err := newProcesses("test", config.ProgramConfig{
			Cmd:          `echo "unterminated`,
			StartSecs:    1,
			StartRetries: 0,
		})
		if err != nil {
			t.Fatalf("newProcesses() returned an unexpected error: %v", err)
		}

		process := processes[0]
		process.mutex.Lock()
		err = process.attemptStartLocked()
		process.mutex.Unlock()
		if err != errUnclosedQuote {
			t.Fatalf("attemptStartLocked() error = %v; want %v", err, errUnclosedQuote)
		}

		lifecycleWaitState(t, process, Fatal, time.Second)
		if process.cmd != nil {
			t.Errorf("attemptStartLocked() command = %#v; want nil", process.cmd)
		}
		if process.pid != 0 {
			t.Errorf("attemptStartLocked() PID = %d; want 0", process.pid)
		}
	})
}

func TestPromoteToRunning(t *testing.T) {
	t.Run("promotes a matching starting process", func(t *testing.T) {
		cmd := exec.Command("sleep", "2")
		p := &Process{
			state: Starting,
			cmd:   cmd,
		}
		done := make(chan struct{})

		go p.promoteToRunning(cmd, done, 10*time.Millisecond)
		lifecycleWaitState(t, p, Running, time.Second)

		p.mutex.Lock()
		gotRetryCount := p.startRetryCount
		p.mutex.Unlock()
		if gotRetryCount != 0 {
			t.Errorf("start retry count = %d; want 0", gotRetryCount)
		}
		close(done)
	})

	t.Run("done channel prevents promotion", func(t *testing.T) {
		cmd := exec.Command("sleep", "1")
		p := &Process{
			state: Starting,
			cmd:   cmd,
		}
		done := make(chan struct{})
		close(done)

		p.promoteToRunning(cmd, done, time.Hour)
		p.mutex.Lock()
		got := p.state
		p.mutex.Unlock()
		if got != Starting {
			t.Errorf("process state = %v; want %v", got, Starting)
		}
	})

	t.Run("ignores a different command", func(t *testing.T) {
		currentCmd := exec.Command("sleep", "1")
		otherCmd := exec.Command("sleep", "1")
		p := &Process{
			state: Starting,
			cmd:   currentCmd,
		}
		done := make(chan struct{})

		p.promoteToRunning(otherCmd, done, 10*time.Millisecond)
		p.mutex.Lock()
		got := p.state
		p.mutex.Unlock()
		if got != Starting {
			t.Errorf("process state = %v; want %v", got, Starting)
		}
	})
}

func TestWatchCmd(t *testing.T) {
	t.Run("stop request sets stopped state", func(t *testing.T) {
		cmd := exec.Command("sleep", "2")
		if err := cmd.Start(); err != nil {
			t.Fatalf("command Start() returned an unexpected error: %v", err)
		}

		p := &Process{
			state:         Starting,
			cmd:           cmd,
			stopRequested: true,
			done:          make(chan struct{}),
			Cfg:           config.ProgramConfig{StartRetries: 0},
		}

		go p.watchCmd(cmd, p.done)
		lifecycleWaitState(t, p, Stopped, 3*time.Second)
		<-p.done

		p.mutex.Lock()
		exitCode := p.exitCode
		pid := p.pid
		p.mutex.Unlock()
		if exitCode != 0 {
			t.Errorf("exit code = %d; want 0", exitCode)
		}
		if pid != 0 {
			t.Errorf("PID = %d; want 0", pid)
		}
	})

	t.Run("exit during start enters fatal state", func(t *testing.T) {
		cmd := exec.Command("sh", "-c", "exit 0")
		if err := cmd.Start(); err != nil {
			t.Fatalf("command Start() returned an unexpected error: %v", err)
		}

		p := &Process{
			state: Starting,
			cmd:   cmd,
			done:  make(chan struct{}),
			Cfg:   config.ProgramConfig{StartRetries: 0},
		}

		go p.watchCmd(cmd, p.done)
		lifecycleWaitState(t, p, Fatal, time.Second)
		<-p.done

		p.mutex.Lock()
		exitCode := p.exitCode
		pid := p.pid
		p.mutex.Unlock()
		if exitCode != 0 {
			t.Errorf("exit code = %d; want 0", exitCode)
		}
		if pid != 0 {
			t.Errorf("PID = %d; want 0", pid)
		}
	})

	t.Run("running exit becomes exited", func(t *testing.T) {
		cmd := exec.Command("sh", "-c", "exit 3")
		if err := cmd.Start(); err != nil {
			t.Fatalf("command Start() returned an unexpected error: %v", err)
		}

		p := &Process{
			state:  Running,
			cmd:    cmd,
			done:   make(chan struct{}),
			policy: config.RestartNever,
			Cfg:    config.ProgramConfig{ExitCodes: []int{0}},
		}

		go p.watchCmd(cmd, p.done)
		lifecycleWaitState(t, p, Exited, time.Second)
		<-p.done

		p.mutex.Lock()
		exitCode := p.exitCode
		pid := p.pid
		p.mutex.Unlock()
		if exitCode != 3 {
			t.Errorf("exit code = %d; want 3", exitCode)
		}
		if pid != 0 {
			t.Errorf("PID = %d; want 0", pid)
		}
	})
}
