package manager

import (
	"errors"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"taskmaster/config"
)

func processWaitState(t *testing.T, p *Process, want State, timeout time.Duration) {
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

func TestNewProcesses(t *testing.T) {
	t.Run("uses one process and configured name", func(t *testing.T) {
		processes, err := newProcesses("web", config.ProgramConfig{
			NumProcs:    1,
			StopSignal:  config.SigHup,
			AutoRestart: config.RestartAlways,
		})
		if err != nil {
			t.Fatalf("newProcesses() returned an unexpected error: %v", err)
		}
		if len(processes) != 1 {
			t.Fatalf("newProcesses() returned %d processes; want 1", len(processes))
		}

		p := processes[0]
		if p.Name != "web" {
			t.Errorf("process name = %q; want %q", p.Name, "web")
		}
		if p.Index != 0 {
			t.Errorf("process index = %d; want 0", p.Index)
		}
		if p.policy != config.RestartAlways {
			t.Errorf("process policy = %q; want %q", p.policy, config.RestartAlways)
		}
		if p.stopSignal != syscall.SIGHUP {
			t.Errorf("stop signal = %v; want %v", p.stopSignal, syscall.SIGHUP)
		}
		if p.state != Stopped {
			t.Errorf("process state = %v; want %v", p.state, Stopped)
		}
	})

	t.Run("creates multiple uniquely named processes", func(t *testing.T) {
		processes, err := newProcesses("worker", config.ProgramConfig{
			NumProcs:   3,
			StopSignal: config.SigTerm,
		})
		if err != nil {
			t.Fatalf("newProcesses() returned an unexpected error: %v", err)
		}
		if len(processes) != 3 {
			t.Fatalf("newProcesses() returned %d processes; want 3", len(processes))
		}

		wantNames := []string{"worker_0", "worker_1", "worker_2"}
		for i, p := range processes {
			if p.Name != wantNames[i] {
				t.Errorf("process %d name = %q; want %q", i, p.Name, wantNames[i])
			}
			if p.Index != i {
				t.Errorf("process %d index = %d; want %d", i, p.Index, i)
			}
		}
	})

	t.Run("treats zero numprocs as one", func(t *testing.T) {
		processes, err := newProcesses("single", config.ProgramConfig{})
		if err != nil {
			t.Fatalf("newProcesses() returned an unexpected error: %v", err)
		}
		if len(processes) != 1 {
			t.Fatalf("newProcesses() returned %d processes; want 1", len(processes))
		}
		if processes[0].Name != "single" {
			t.Errorf("process name = %q; want %q", processes[0].Name, "single")
		}
	})
}

func TestProcessStartStatusAndStop(t *testing.T) {
	p, err := newProcesses("long-running", config.ProgramConfig{
		Cmd:          "sleep 10",
		NumProcs:     1,
		StartSecs:    0,
		StartRetries: 0,
		StopSignal:   config.SigTerm,
		StopWaitSecs: 2,
		AutoRestart:  config.RestartNever,
	})
	if err != nil {
		t.Fatalf("newProcesses() returned an unexpected error: %v", err)
	}

	process := p[0]
	status := process.Status()
	if status.Name != "long-running" {
		t.Errorf("initial status name = %q; want %q", status.Name, "long-running")
	}
	if status.State != Stopped {
		t.Errorf("initial status state = %v; want %v", status.State, Stopped)
	}
	if status.PID != 0 {
		t.Errorf("initial status PID = %d; want 0", status.PID)
	}
	if status.Uptime != 0 {
		t.Errorf("initial status uptime = %v; want 0", status.Uptime)
	}

	if err := process.Start(); err != nil {
		t.Fatalf("Start() returned an unexpected error: %v", err)
	}
	processWaitState(t, process, Running, time.Second)

	status = process.Status()
	if status.State != Running {
		t.Errorf("running status state = %v; want %v", status.State, Running)
	}
	if status.PID <= 0 {
		t.Errorf("running status PID = %d; want a positive PID", status.PID)
	}

	pid := status.PID
	if err := process.Start(); err != nil {
		t.Fatalf("second Start() returned an unexpected error: %v", err)
	}
	status = process.Status()
	if status.PID != pid {
		t.Errorf("second Start() changed PID from %d to %d", pid, status.PID)
	}

	if err := process.Stop(); err != nil {
		t.Fatalf("Stop() returned an unexpected error: %v", err)
	}
	processWaitState(t, process, Stopped, time.Second)

	status = process.Status()
	if status.State != Stopped {
		t.Errorf("stopped status state = %v; want %v", status.State, Stopped)
	}
	if status.PID != 0 {
		t.Errorf("stopped status PID = %d; want 0", status.PID)
	}
	if status.Uptime != 0 {
		t.Errorf("stopped status uptime = %v; want 0", status.Uptime)
	}
}

func TestProcessStopNotRunning(t *testing.T) {
	for _, state := range []State{Stopped, Exited, Fatal} {
		t.Run(string(state), func(t *testing.T) {
			p := &Process{
				Name:  "test",
				state: state,
			}

			err := p.Stop()
			if !errors.Is(err, ErrNotRunning) {
				t.Errorf("Stop() error = %v; want %v", err, ErrNotRunning)
			}
		})
	}
}

func TestProcessStopBackoff(t *testing.T) {
	cancel := make(chan struct{})
	p := &Process{
		Name:          "test",
		state:         Backoff,
		backoffCancel: cancel,
	}

	if err := p.Stop(); err != nil {
		t.Fatalf("Stop() returned an unexpected error: %v", err)
	}

	p.mutex.Lock()
	gotState := p.state
	backoffCancel := p.backoffCancel
	p.mutex.Unlock()

	if gotState != Stopped {
		t.Errorf("process state = %v; want %v", gotState, Stopped)
	}
	if backoffCancel != nil {
		t.Errorf("backoffCancel = %#v; want nil", backoffCancel)
	}
	select {
	case <-cancel:
	default:
		t.Error("backoff cancellation channel was not closed")
	}
}

func TestProcessStopStoppingWaitsForDone(t *testing.T) {
	done := make(chan struct{})
	p := &Process{
		Name:  "test",
		state: Stopping,
		done:  done,
	}

	close(done)
	if err := p.Stop(); err != nil {
		t.Fatalf("Stop() returned an unexpected error: %v", err)
	}
}

func TestProcessStatusRunningUptime(t *testing.T) {
	p := &Process{
		Name:      "test",
		state:     Running,
		pid:       1234,
		startedAt: time.Now().Add(-250 * time.Millisecond),
	}

	status := p.Status()
	if status.Name != "test" {
		t.Errorf("status name = %q; want %q", status.Name, "test")
	}
	if status.State != Running {
		t.Errorf("status state = %v; want %v", status.State, Running)
	}
	if status.PID != 1234 {
		t.Errorf("status PID = %d; want 1234", status.PID)
	}
	if status.Uptime < 200*time.Millisecond {
		t.Errorf("status uptime = %v; want at least 200ms", status.Uptime)
	}
}

func TestProcessStartBuildFailure(t *testing.T) {
	p, err := newProcesses("bad", config.ProgramConfig{
		Cmd:          `echo "unterminated`,
		StartSecs:    1,
		StartRetries: 0,
		StopSignal:   config.SigTerm,
	})
	if err != nil {
		t.Fatalf("newProcesses() returned an unexpected error: %v", err)
	}

	process := p[0]
	err = process.Start()
	if !errors.Is(err, errUnclosedQuote) {
		t.Errorf("Start() error = %v; want %v", err, errUnclosedQuote)
	}
	processWaitState(t, process, Fatal, time.Second)

	status := process.Status()
	if status.State != Fatal {
		t.Errorf("status state = %v; want %v", status.State, Fatal)
	}
	if status.PID != 0 {
		t.Errorf("status PID = %d; want 0", status.PID)
	}
}

func TestProcessStopWithTimeoutKillsProcess(t *testing.T) {
	cmd := exec.Command("sh", "-c", "trap '' TERM; while :; do sleep 1; done")
	if err := cmd.Start(); err != nil {
		t.Fatalf("command Start() returned an unexpected error: %v", err)
	}

	done := make(chan struct{})
	p := &Process{
		Name:          "stubborn",
		state:         Running,
		Cfg:           config.ProgramConfig{StopWaitSecs: 0},
		cmd:           cmd,
		done:          done,
		stopRequested: false,
		stopSignal:    syscall.SIGTERM,
		pid:           cmd.Process.Pid,
		startedAt:     time.Now(),
		policy:        config.RestartNever,
	}
	go p.watchCmd(cmd, done)

	if err := p.Stop(); err != nil {
		t.Fatalf("Stop() returned an unexpected error: %v", err)
	}
	processWaitState(t, p, Stopped, 2*time.Second)
}
