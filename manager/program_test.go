package manager

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"taskmaster/config"
	"taskmaster/logger"
)

// Une config qui lance `numprocs` "sleep 10", RUNNING immediatement (startsecs = 0).
func sleepConfig(numprocs int) config.ProgramConfig {
	return config.ProgramConfig{
		Cmd:          "sleep 10",
		NumProcs:     numprocs,
		Umask:        -1, // ne pas toucher au umask du process de test
		StartSecs:    0,
		StartRetries: 0,
		StopSignal:   config.SigTerm,
		StopWaitSecs: 2,
		AutoRestart:  config.RestartNever,
		ExitCodes:    []int{0},
	}
}

// newTestProgram cree un programme et garantit qu'aucun process ne survit au test.
func newTestProgram(t *testing.T, name string, cfg config.ProgramConfig) *Program {
	t.Helper()

	cfg.Name = name
	prog, err := newProgram(name, cfg, nil)
	if err != nil {
		t.Fatalf("newProgram() returned an unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = prog.Stop() })

	return prog
}

// Attend qu'un process atteigne l'etat voulu (helper local a ce fichier).
func programWaitProcess(t *testing.T, p *Process, want State, timeout time.Duration) {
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
	t.Fatalf("process %s state = %v; want %v", p.Name, got, want)
}

func programWaitState(t *testing.T, prog *Program, want State, timeout time.Duration) {
	t.Helper()
	for _, p := range prog.Processes {
		programWaitProcess(t, p, want, timeout)
	}
}

func statusNames(statuses []ProcessStatus) []string {
	names := make([]string, 0, len(statuses))
	for _, s := range statuses {
		names = append(names, s.Name)
	}
	return names
}

func TestNewProgram(t *testing.T) {
	tests := []struct {
		name      string
		numprocs  int
		wantNames []string
	}{
		{"un process : nom du programme", 1, []string{"solo"}},
		{"numprocs zero compte pour un", 0, []string{"solo"}},
		{"plusieurs process : suffixes", 3, []string{"solo_0", "solo_1", "solo_2"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := sleepConfig(tt.numprocs)
			cfg.Name = "solo"

			prog, err := newProgram("solo", cfg, nil)
			if err != nil {
				t.Fatalf("newProgram() returned an unexpected error: %v", err)
			}
			if prog.Name != "solo" {
				t.Errorf("program name = %q; want %q", prog.Name, "solo")
			}
			if prog.Cfg.Cmd != cfg.Cmd {
				t.Errorf("program config command = %q; want %q", prog.Cfg.Cmd, cfg.Cmd)
			}

			var names []string
			for _, p := range prog.Processes {
				names = append(names, p.Name)
				if p.state != Stopped {
					t.Errorf("process %s state = %v; want %v", p.Name, p.state, Stopped)
				}
			}
			if !slices.Equal(names, tt.wantNames) {
				t.Errorf("process names = %v; want %v", names, tt.wantNames)
			}
		})
	}
}

// Le logger donne a newProgram doit arriver jusqu'a chaque process.
func TestNewProgramPropagatesLogger(t *testing.T) {
	var buf bytes.Buffer
	log := logger.New(&buf, logger.Debug)

	cfg := sleepConfig(3)
	cfg.Name = "web"
	prog, err := newProgram("web", cfg, log)
	if err != nil {
		t.Fatalf("newProgram() returned an unexpected error: %v", err)
	}

	for _, p := range prog.Processes {
		if p.log != log {
			t.Errorf("process %s does not use the logger given to newProgram", p.Name)
		}
	}
}

func TestProgramStatusBeforeStart(t *testing.T) {
	prog := newTestProgram(t, "web", sleepConfig(3))

	statuses := prog.Status()
	if got, want := statusNames(statuses), []string{"web_0", "web_1", "web_2"}; !slices.Equal(got, want) {
		t.Fatalf("status names = %v; want %v", got, want)
	}
	for _, s := range statuses {
		if s.State != Stopped {
			t.Errorf("%s state = %v; want %v", s.Name, s.State, Stopped)
		}
		if s.PID != 0 {
			t.Errorf("%s PID = %d; want 0", s.Name, s.PID)
		}
		if s.Uptime != 0 {
			t.Errorf("%s uptime = %v; want 0", s.Name, s.Uptime)
		}
	}
}

func TestProgramStartAndStop(t *testing.T) {
	prog := newTestProgram(t, "web", sleepConfig(3))

	if err := prog.Start(); err != nil {
		t.Fatalf("Start() returned an unexpected error: %v", err)
	}
	programWaitState(t, prog, Running, time.Second)

	// Chaque process a son propre PID.
	pids := make(map[int]string)
	for _, s := range prog.Status() {
		if s.State != Running {
			t.Errorf("%s state = %v; want %v", s.Name, s.State, Running)
		}
		if s.PID <= 0 {
			t.Errorf("%s PID = %d; want a positive PID", s.Name, s.PID)
		}
		if other, dup := pids[s.PID]; dup {
			t.Errorf("%s and %s share PID %d", other, s.Name, s.PID)
		}
		pids[s.PID] = s.Name
	}

	if err := prog.Stop(); err != nil {
		t.Fatalf("Stop() returned an unexpected error: %v", err)
	}
	programWaitState(t, prog, Stopped, 3*time.Second)

	for _, s := range prog.Status() {
		if s.PID != 0 {
			t.Errorf("%s PID = %d after Stop(); want 0", s.Name, s.PID)
		}
	}
}

// Start ne doit pas relancer ce qui tourne deja, ni renvoyer d'erreur pour ca.
func TestProgramStartIgnoresAlreadyRunning(t *testing.T) {
	t.Run("deux Start de suite", func(t *testing.T) {
		prog := newTestProgram(t, "web", sleepConfig(2))

		if err := prog.Start(); err != nil {
			t.Fatalf("first Start() returned an unexpected error: %v", err)
		}
		before := prog.Status()

		if err := prog.Start(); err != nil {
			t.Fatalf("second Start() returned an unexpected error: %v", err)
		}
		after := prog.Status()

		for i := range before {
			if before[i].PID != after[i].PID {
				t.Errorf("%s PID changed from %d to %d", before[i].Name, before[i].PID, after[i].PID)
			}
		}
	})

	t.Run("un process deja lance, les autres demarrent", func(t *testing.T) {
		prog := newTestProgram(t, "web", sleepConfig(3))

		if err := prog.Processes[0].Start(); err != nil {
			t.Fatalf("Start() of web_0 returned an unexpected error: %v", err)
		}
		pid := prog.Processes[0].Status().PID

		if err := prog.Start(); err != nil {
			t.Fatalf("program Start() returned an unexpected error: %v", err)
		}
		programWaitState(t, prog, Running, time.Second)

		if got := prog.Processes[0].Status().PID; got != pid {
			t.Errorf("web_0 PID changed from %d to %d", pid, got)
		}
	})
}

func TestProgramStartAfterStop(t *testing.T) {
	prog := newTestProgram(t, "web", sleepConfig(2))

	if err := prog.Start(); err != nil {
		t.Fatalf("Start() returned an unexpected error: %v", err)
	}
	if err := prog.Stop(); err != nil {
		t.Fatalf("Stop() returned an unexpected error: %v", err)
	}
	programWaitState(t, prog, Stopped, 3*time.Second)

	if err := prog.Start(); err != nil {
		t.Fatalf("second Start() returned an unexpected error: %v", err)
	}
	programWaitState(t, prog, Running, time.Second)
}

// Une commande invalide echoue pour chaque process : toutes les erreurs sont
// renvoyees, prefixees par le nom du process.
func TestProgramStartErrors(t *testing.T) {
	cfg := sleepConfig(2)
	cfg.Cmd = `echo "unterminated`
	cfg.StartSecs = 1
	prog := newTestProgram(t, "bad", cfg)

	err := prog.Start()
	if err == nil {
		t.Fatal("Start() returned no error for an invalid command")
	}
	if !errors.Is(err, errUnclosedQuote) {
		t.Errorf("Start() error = %v; want it to wrap %v", err, errUnclosedQuote)
	}
	for _, name := range []string{"bad_0", "bad_1"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("Start() error %q does not mention %q", err, name)
		}
	}
	if lines := strings.Count(err.Error(), "\n") + 1; lines != 2 {
		t.Errorf("Start() error has %d lines; want 2 (one per process):\n%v", lines, err)
	}

	for _, s := range prog.Status() {
		if s.State != Fatal {
			t.Errorf("%s state = %v; want %v", s.Name, s.State, Fatal)
		}
	}
}

// Arreter un programme dont les process sont deja arretes n'est pas une erreur
// (c'est le cas normal au Shutdown pour un programme qui n'a jamais demarre).
func TestProgramStopNotRunning(t *testing.T) {
	prog := newTestProgram(t, "web", sleepConfig(3))

	if err := prog.Stop(); err != nil {
		t.Fatalf("Stop() returned an unexpected error: %v", err)
	}
	for _, s := range prog.Status() {
		if s.State != Stopped {
			t.Errorf("%s state = %v; want %v", s.Name, s.State, Stopped)
		}
	}
}

// Meme chose pour un process qui s'est termine tout seul (EXITED), comme le
// "sleeper" du log qui avait fini son `sleep 300` avant le shutdown.
func TestProgramStopExitedProcess(t *testing.T) {
	cfg := sleepConfig(1)
	cfg.Cmd = "true"
	prog := newTestProgram(t, "short", cfg)

	if err := prog.Start(); err != nil {
		t.Fatalf("Start() returned an unexpected error: %v", err)
	}
	programWaitState(t, prog, Exited, 2*time.Second)

	if err := prog.Stop(); err != nil {
		t.Fatalf("Stop() returned an unexpected error: %v", err)
	}
}

// Un arret partiel arrete ce qui tourne et ignore ce qui ne tournait pas.
func TestProgramStopPartial(t *testing.T) {
	prog := newTestProgram(t, "web", sleepConfig(3))

	if err := prog.Processes[1].Start(); err != nil {
		t.Fatalf("Start() of web_1 returned an unexpected error: %v", err)
	}
	programWaitProcess(t, prog.Processes[1], Running, time.Second)

	if err := prog.Stop(); err != nil {
		t.Fatalf("Stop() returned an unexpected error: %v", err)
	}

	programWaitState(t, prog, Stopped, 3*time.Second)
	if pid := prog.Processes[1].Status().PID; pid != 0 {
		t.Errorf("web_1 PID = %d after Stop(); want 0", pid)
	}
}

func TestProgramSingleProcess(t *testing.T) {
	prog := newTestProgram(t, "solo", sleepConfig(1))

	if err := prog.Start(); err != nil {
		t.Fatalf("Start() returned an unexpected error: %v", err)
	}
	programWaitState(t, prog, Running, time.Second)

	statuses := prog.Status()
	if len(statuses) != 1 || statuses[0].Name != "solo" {
		t.Fatalf("status = %+v; want a single process named %q", statuses, "solo")
	}

	if err := prog.Stop(); err != nil {
		t.Fatalf("Stop() returned an unexpected error: %v", err)
	}
	programWaitState(t, prog, Stopped, 3*time.Second)
}