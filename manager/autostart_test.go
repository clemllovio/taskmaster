package manager

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"taskmaster/config"
	"taskmaster/logger"
)

// Un programme "sleep 10", RUNNING immediatement (startsecs = 0).
func autostartConfig(name string, numprocs int, autostart bool) config.ProgramConfig {
	return config.ProgramConfig{
		Name:         name,
		Cmd:          "sleep 10",
		NumProcs:     numprocs,
		Umask:        -1, // ne pas toucher au umask du process de test
		AutoStart:    autostart,
		AutoRestart:  config.RestartNever,
		ExitCodes:    []int{0},
		StartSecs:    0,
		StartRetries: 0,
		StopSignal:   config.SigTerm,
		StopWaitSecs: 2,
	}
}

// Un programme dont la commande ne peut pas etre analysee : FATAL tout de suite.
func badAutostartConfig(name string, autostart bool) config.ProgramConfig {
	cfg := autostartConfig(name, 1, autostart)
	cfg.Cmd = `echo "unterminated`
	cfg.StartSecs = 1
	return cfg
}

// newAutostartManager cree un manager et garantit qu'aucun process ne survit au test.
func newAutostartManager(t *testing.T, cfgs []config.ProgramConfig, log *logger.Logger) Manager {
	t.Helper()

	mgr, err := New(cfgs, log)
	if err != nil {
		t.Fatalf("New() returned an unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Shutdown() })

	return mgr
}

func autostartStates(mgr Manager) map[string]State {
	states := make(map[string]State)
	for _, s := range mgr.Status() {
		states[s.Name] = s.State
	}
	return states
}

func autostartPIDs(mgr Manager) map[string]int {
	pids := make(map[string]int)
	for _, s := range mgr.Status() {
		pids[s.Name] = s.PID
	}
	return pids
}

func TestAutoStartOnlyStartsAutostartPrograms(t *testing.T) {
	mgr := newAutostartManager(t, []config.ProgramConfig{
		autostartConfig("alpha", 2, true),
		autostartConfig("manual", 1, false),
		autostartConfig("gamma", 1, true),
	}, nil)

	if err := mgr.AutoStart(); err != nil {
		t.Fatalf("AutoStart() returned an unexpected error: %v", err)
	}

	want := map[string]State{
		"alpha_0": Running,
		"alpha_1": Running,
		"gamma":   Running,
		"manual":  Stopped,
	}
	got := autostartStates(mgr)
	for name, state := range want {
		if got[name] != state {
			t.Errorf("%s state = %v; want %v", name, got[name], state)
		}
	}
	if len(got) != len(want) {
		t.Errorf("Status() returned %d processes; want %d", len(got), len(want))
	}
}

func TestAutoStartNothingToStart(t *testing.T) {
	t.Run("aucun programme en autostart", func(t *testing.T) {
		mgr := newAutostartManager(t, []config.ProgramConfig{
			autostartConfig("a", 1, false),
			autostartConfig("b", 2, false),
		}, nil)

		if err := mgr.AutoStart(); err != nil {
			t.Fatalf("AutoStart() returned an unexpected error: %v", err)
		}
		for name, state := range autostartStates(mgr) {
			if state != Stopped {
				t.Errorf("%s state = %v; want %v", name, state, Stopped)
			}
		}
	})

	t.Run("aucun programme du tout", func(t *testing.T) {
		mgr := newAutostartManager(t, nil, nil)

		if err := mgr.AutoStart(); err != nil {
			t.Fatalf("AutoStart() returned an unexpected error: %v", err)
		}
		if got := mgr.Status(); len(got) != 0 {
			t.Errorf("Status() = %+v; want empty", got)
		}
	})
}

// Un programme qui echoue ne doit pas empecher les autres de demarrer.
func TestAutoStartContinuesAfterFailure(t *testing.T) {
	mgr := newAutostartManager(t, []config.ProgramConfig{
		autostartConfig("good", 2, true),
		badAutostartConfig("bad", true),
		autostartConfig("manual", 1, false),
	}, nil)

	err := mgr.AutoStart()
	if err == nil {
		t.Fatal("AutoStart() returned no error for an invalid command")
	}
	if !errors.Is(err, errUnclosedQuote) {
		t.Errorf("AutoStart() error = %v; want it to wrap %v", err, errUnclosedQuote)
	}
	if !strings.Contains(err.Error(), "autostart bad") {
		t.Errorf("AutoStart() error %q does not mention %q", err, "autostart bad")
	}
	if strings.Contains(err.Error(), "good") || strings.Contains(err.Error(), "manual") {
		t.Errorf("AutoStart() error %q should only concern the failing program", err)
	}

	want := map[string]State{
		"good_0": Running,
		"good_1": Running,
		"bad":    Fatal,
		"manual": Stopped,
	}
	got := autostartStates(mgr)
	for name, state := range want {
		if got[name] != state {
			t.Errorf("%s state = %v; want %v", name, got[name], state)
		}
	}
}

// Un programme invalide mais sans autostart n'est jamais lance : pas d'erreur.
func TestAutoStartIgnoresInvalidProgramWithoutAutostart(t *testing.T) {
	mgr := newAutostartManager(t, []config.ProgramConfig{
		badAutostartConfig("bad", false),
	}, nil)

	if err := mgr.AutoStart(); err != nil {
		t.Fatalf("AutoStart() returned an unexpected error: %v", err)
	}
	if got := autostartStates(mgr)["bad"]; got != Stopped {
		t.Errorf("bad state = %v; want %v", got, Stopped)
	}
}

// Les programmes sont traites par ordre alphabetique, donc les erreurs aussi,
// quel que soit l'ordre de la config.
func TestAutoStartErrorsAreSorted(t *testing.T) {
	mgr := newAutostartManager(t, []config.ProgramConfig{
		badAutostartConfig("zeta", true),
		badAutostartConfig("alpha", true),
		badAutostartConfig("mid", true),
	}, nil)

	err := mgr.AutoStart()
	if err == nil {
		t.Fatal("AutoStart() returned no error for invalid commands")
	}

	lines := strings.Split(err.Error(), "\n")
	want := []string{"autostart alpha", "autostart mid", "autostart zeta"}
	if len(lines) != len(want) {
		t.Fatalf("AutoStart() error has %d lines; want %d:\n%v", len(lines), len(want), err)
	}
	for i, prefix := range want {
		if !strings.HasPrefix(lines[i], prefix) {
			t.Errorf("line %d = %q; want prefix %q", i, lines[i], prefix)
		}
	}
}

// Rappeler AutoStart ne relance pas ce qui tourne deja.
func TestAutoStartTwice(t *testing.T) {
	mgr := newAutostartManager(t, []config.ProgramConfig{
		autostartConfig("web", 2, true),
	}, nil)

	if err := mgr.AutoStart(); err != nil {
		t.Fatalf("first AutoStart() returned an unexpected error: %v", err)
	}
	before := autostartPIDs(mgr)

	if err := mgr.AutoStart(); err != nil {
		t.Fatalf("second AutoStart() returned an unexpected error: %v", err)
	}
	after := autostartPIDs(mgr)

	for name, pid := range before {
		if pid <= 0 {
			t.Errorf("%s PID = %d after first AutoStart(); want a positive PID", name, pid)
		}
		if after[name] != pid {
			t.Errorf("%s PID changed from %d to %d", name, pid, after[name])
		}
	}
}

// Suppose le log "autostart: ..." ajoute dans AutoStart pour chaque programme lance.
func TestAutoStartLogs(t *testing.T) {
	var buf bytes.Buffer
	log := logger.New(&buf, logger.Debug)

	mgr := newAutostartManager(t, []config.ProgramConfig{
		autostartConfig("web", 1, true),
		autostartConfig("manual", 1, false),
	}, log)

	if err := mgr.AutoStart(); err != nil {
		t.Fatalf("AutoStart() returned an unexpected error: %v", err)
	}

	out := buf.String()
	if !strings.Contains(out, "autostart") || !strings.Contains(out, "web") {
		t.Errorf("log = %q; want an autostart line mentioning web", out)
	}
	if strings.Contains(out, "manual") {
		t.Errorf("log = %q; the program without autostart must not appear", out)
	}
}