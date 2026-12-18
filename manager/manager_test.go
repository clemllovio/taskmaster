package manager

import (
	"bytes"
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"taskmaster/config"
	"taskmaster/logger"
)

// ============================ Helpers ============================

// Un programme "sleep 10", RUNNING immediatement (startsecs = 0).
func mgrConfig(name string, numprocs int) config.ProgramConfig {
	return config.ProgramConfig{
		Name:         name,
		Cmd:          "sleep 10",
		NumProcs:     numprocs,
		Umask:        -1, // ne pas toucher au umask du process de test
		AutoRestart:  config.RestartNever,
		ExitCodes:    []int{0},
		StartSecs:    0,
		StartRetries: 0,
		StopSignal:   config.SigTerm,
		StopWaitSecs: 2,
	}
}

// Un programme dont la commande ne peut pas etre analysee : FATAL tout de suite.
func mgrBadConfig(name string) config.ProgramConfig {
	cfg := mgrConfig(name, 1)
	cfg.Cmd = `echo "unterminated`
	cfg.StartSecs = 1
	return cfg
}

// Un programme qui ignore SIGTERM : il faut attendre stopwaitsecs puis le SIGKILL.
func mgrStubbornConfig(name string, numprocs int) config.ProgramConfig {
	cfg := mgrConfig(name, numprocs)
	cfg.Cmd = `sh -c 'trap "" TERM; while :; do sleep 1; done'`
	cfg.StopWaitSecs = 1
	return cfg
}

// newMgrTest cree un manager et garantit qu'aucun process ne survit au test.
func newMgrTest(t *testing.T, log *logger.Logger, cfgs ...config.ProgramConfig) Manager {
	t.Helper()

	mgr, err := New(cfgs, log)
	if err != nil {
		t.Fatalf("New() returned an unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Shutdown() })

	return mgr
}

func mgrStates(mgr Manager) map[string]State {
	states := make(map[string]State)
	for _, s := range mgr.Status() {
		states[s.Name] = s.State
	}
	return states
}

func mgrPIDs(mgr Manager) map[string]int {
	pids := make(map[string]int)
	for _, s := range mgr.Status() {
		pids[s.Name] = s.PID
	}
	return pids
}

// Verifie l'etat de plusieurs process d'un coup (en attendant un peu si besoin).
func mgrExpectStates(t *testing.T, mgr Manager, want map[string]State) {
	t.Helper()

	deadline := time.Now().Add(2 * time.Second)
	for {
		got := mgrStates(mgr)
		ok := true
		for name, state := range want {
			if got[name] != state {
				ok = false
				break
			}
		}
		if ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("states = %v; want %v", got, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// ============================ New ============================

func TestNew(t *testing.T) {
	log := logger.New(io.Discard, logger.Debug)
	mgr := newMgrTest(t, log, mgrConfig("web", 1), mgrConfig("worker", 3))
	m := mgr.(*manager)

	if got, want := slices.Sorted(maps.Keys(m.programs)), []string{"web", "worker"}; !slices.Equal(got, want) {
		t.Errorf("programs = %v; want %v", got, want)
	}
	wantProcs := []string{"web", "worker_0", "worker_1", "worker_2"}
	if got := slices.Sorted(maps.Keys(m.processes)); !slices.Equal(got, wantProcs) {
		t.Errorf("processes = %v; want %v", got, wantProcs)
	}
	if m.shuttingDown {
		t.Error("a new manager must not be shutting down")
	}
	if m.done == nil {
		t.Error("done channel must be initialised")
	}
	if m.log != log {
		t.Error("manager does not keep the logger it was given")
	}

	// Les maps pointent vers les memes *Process, et ils partagent le logger.
	for name, p := range m.processes {
		if p.Name != name {
			t.Errorf("processes[%q] has name %q", name, p.Name)
		}
		if p.log != log {
			t.Errorf("process %s does not use the manager's logger", name)
		}
	}
	for _, prog := range m.programs {
		for _, p := range prog.Processes {
			if m.processes[p.Name] != p {
				t.Errorf("process %s differs between programs and processes maps", p.Name)
			}
		}
	}
}

func TestNewWithoutPrograms(t *testing.T) {
	mgr := newMgrTest(t, nil)

	if got := mgr.Status(); len(got) != 0 {
		t.Errorf("Status() = %+v; want empty", got)
	}
}

// ============================ Status ============================

func TestManagerStatusIsSorted(t *testing.T) {
	// Ordre de config volontairement desordonne.
	mgr := newMgrTest(t, nil, mgrConfig("zeta", 1), mgrConfig("alpha", 1), mgrConfig("mid", 2))

	var names []string
	for _, s := range mgr.Status() {
		names = append(names, s.Name)
	}
	want := []string{"alpha", "mid_0", "mid_1", "zeta"}
	if !slices.Equal(names, want) {
		t.Errorf("Status() names = %v; want %v", names, want)
	}
}

func TestManagerStatusInitial(t *testing.T) {
	mgr := newMgrTest(t, nil, mgrConfig("web", 1), mgrConfig("worker", 2))

	statuses := mgr.Status()
	if len(statuses) != 3 {
		t.Fatalf("Status() returned %d processes; want 3", len(statuses))
	}
	for _, s := range statuses {
		if s.State != Stopped {
			t.Errorf("%s state = %v; want %v", s.Name, s.State, Stopped)
		}
		if s.PID != 0 || s.Uptime != 0 {
			t.Errorf("%s PID = %d, uptime = %v; want 0 and 0", s.Name, s.PID, s.Uptime)
		}
	}
}

func TestManagerStatusRunning(t *testing.T) {
	mgr := newMgrTest(t, nil, mgrConfig("worker", 2))

	if err := mgr.Start([]string{"worker_1"}); err != nil {
		t.Fatalf("Start() returned an unexpected error: %v", err)
	}

	for _, s := range mgr.Status() {
		switch s.Name {
		case "worker_0":
			if s.State != Stopped || s.PID != 0 {
				t.Errorf("worker_0 = %v pid %d; want %v pid 0", s.State, s.PID, Stopped)
			}
		case "worker_1":
			if s.State != Running || s.PID <= 0 {
				t.Errorf("worker_1 = %v pid %d; want %v and a positive PID", s.State, s.PID, Running)
			}
		}
	}
}

// ============================ Start ============================

func TestManagerStart(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want map[string]State
	}{
		{
			name: "un process nomme",
			args: []string{"worker_1"},
			want: map[string]State{"web": Stopped, "worker_0": Stopped, "worker_1": Running, "worker_2": Stopped},
		},
		{
			name: "un programme entier avec :*",
			args: []string{"worker:*"},
			want: map[string]State{"web": Stopped, "worker_0": Running, "worker_1": Running, "worker_2": Running},
		},
		{
			name: "programme a un seul process avec :*",
			args: []string{"web:*"},
			want: map[string]State{"web": Running, "worker_0": Stopped, "worker_1": Stopped, "worker_2": Stopped},
		},
		{
			name: "all",
			args: []string{"all"},
			want: map[string]State{"web": Running, "worker_0": Running, "worker_1": Running, "worker_2": Running},
		},
		{
			name: "plusieurs noms",
			args: []string{"web", "worker_2"},
			want: map[string]State{"web": Running, "worker_0": Stopped, "worker_1": Stopped, "worker_2": Running},
		},
		{
			name: "doublons ignores",
			args: []string{"web", "web", "web:*"},
			want: map[string]State{"web": Running, "worker_0": Stopped, "worker_1": Stopped, "worker_2": Stopped},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mgr := newMgrTest(t, nil, mgrConfig("web", 1), mgrConfig("worker", 3))

			if err := mgr.Start(tt.args); err != nil {
				t.Fatalf("Start(%v) returned an unexpected error: %v", tt.args, err)
			}
			mgrExpectStates(t, mgr, tt.want)
		})
	}
}

func TestManagerStartEmpty(t *testing.T) {
	mgr := newMgrTest(t, nil, mgrConfig("web", 1))

	for name, args := range map[string][]string{"nil": nil, "vide": {}} {
		t.Run(name, func(t *testing.T) {
			if err := mgr.Start(args); err != nil {
				t.Errorf("Start(%v) returned an unexpected error: %v", args, err)
			}
			mgrExpectStates(t, mgr, map[string]State{"web": Stopped})
		})
	}
}

func TestManagerStartAlreadyRunning(t *testing.T) {
	t.Run("process nomme explicitement : erreur", func(t *testing.T) {
		mgr := newMgrTest(t, nil, mgrConfig("worker", 3))

		if err := mgr.Start([]string{"worker_1"}); err != nil {
			t.Fatalf("first Start() returned an unexpected error: %v", err)
		}
		pid := mgrPIDs(mgr)["worker_1"]

		err := mgr.Start([]string{"worker_1"})
		if !errors.Is(err, ErrAlreadyRunning) {
			t.Errorf("Start() error = %v; want it to wrap %v", err, ErrAlreadyRunning)
		}
		if got := mgrPIDs(mgr)["worker_1"]; got != pid {
			t.Errorf("worker_1 PID changed from %d to %d", pid, got)
		}
	})

	t.Run("via :* : ignore, les autres demarrent", func(t *testing.T) {
		mgr := newMgrTest(t, nil, mgrConfig("worker", 3))

		if err := mgr.Start([]string{"worker_1"}); err != nil {
			t.Fatalf("first Start() returned an unexpected error: %v", err)
		}
		pid := mgrPIDs(mgr)["worker_1"]

		if err := mgr.Start([]string{"worker:*"}); err != nil {
			t.Fatalf("Start(worker:*) returned an unexpected error: %v", err)
		}
		mgrExpectStates(t, mgr, map[string]State{"worker_0": Running, "worker_1": Running, "worker_2": Running})
		if got := mgrPIDs(mgr)["worker_1"]; got != pid {
			t.Errorf("worker_1 PID changed from %d to %d", pid, got)
		}
	})

	t.Run("via all : ignore", func(t *testing.T) {
		mgr := newMgrTest(t, nil, mgrConfig("web", 1), mgrConfig("worker", 2))

		if err := mgr.Start([]string{"all"}); err != nil {
			t.Fatalf("first Start() returned an unexpected error: %v", err)
		}
		before := mgrPIDs(mgr)

		if err := mgr.Start([]string{"all"}); err != nil {
			t.Fatalf("second Start(all) returned an unexpected error: %v", err)
		}
		for name, pid := range mgrPIDs(mgr) {
			if pid != before[name] {
				t.Errorf("%s PID changed from %d to %d", name, before[name], pid)
			}
		}
	})

	t.Run("nomme explicitement apres all : erreur", func(t *testing.T) {
		mgr := newMgrTest(t, nil, mgrConfig("web", 1))

		if err := mgr.Start([]string{"all"}); err != nil {
			t.Fatalf("first Start() returned an unexpected error: %v", err)
		}
		// "web" est a la fois dans all et nomme : il compte comme explicite.
		if err := mgr.Start([]string{"all", "web"}); !errors.Is(err, ErrAlreadyRunning) {
			t.Errorf("Start() error = %v; want it to wrap %v", err, ErrAlreadyRunning)
		}
	})
}

func TestManagerStartErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want error
	}{
		{"process inconnu", []string{"ghost"}, ErrNoSuchProcess},
		{"programme inconnu", []string{"ghost:*"}, ErrNoSuchProgram},
		{"nom d'un programme a plusieurs process sans :*", []string{"worker"}, ErrNoSuchProcess},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mgr := newMgrTest(t, nil, mgrConfig("worker", 2))

			err := mgr.Start(tt.args)
			if !errors.Is(err, tt.want) {
				t.Errorf("Start(%v) error = %v; want it to wrap %v", tt.args, err, tt.want)
			}
			mgrExpectStates(t, mgr, map[string]State{"worker_0": Stopped, "worker_1": Stopped})
		})
	}
}

// Un nom invalide n'empeche pas de demarrer les autres.
func TestManagerStartPartialErrors(t *testing.T) {
	mgr := newMgrTest(t, nil, mgrConfig("web", 1), mgrConfig("worker", 2))

	err := mgr.Start([]string{"ghost", "web", "nope:*", "worker_1"})
	if !errors.Is(err, ErrNoSuchProcess) || !errors.Is(err, ErrNoSuchProgram) {
		t.Errorf("Start() error = %v; want both %v and %v", err, ErrNoSuchProcess, ErrNoSuchProgram)
	}
	mgrExpectStates(t, mgr, map[string]State{"web": Running, "worker_0": Stopped, "worker_1": Running})
}

func TestManagerStartInvalidCommand(t *testing.T) {
	mgr := newMgrTest(t, nil, mgrBadConfig("bad"), mgrConfig("web", 1))

	err := mgr.Start([]string{"bad", "web"})
	if !errors.Is(err, errUnclosedQuote) {
		t.Errorf("Start() error = %v; want it to wrap %v", err, errUnclosedQuote)
	}
	mgrExpectStates(t, mgr, map[string]State{"bad": Fatal, "web": Running})
}

func TestManagerStartWhileShuttingDown(t *testing.T) {
	mgr := newMgrTest(t, nil, mgrConfig("web", 1))

	if err := mgr.Shutdown(); err != nil {
		t.Fatalf("Shutdown() returned an unexpected error: %v", err)
	}

	err := mgr.Start([]string{"web"})
	if err == nil || !strings.Contains(err.Error(), "shutting down") {
		t.Errorf("Start() error = %v; want a \"shutting down\" error", err)
	}
	mgrExpectStates(t, mgr, map[string]State{"web": Stopped})
}

// ============================ Stop ============================

func TestManagerStop(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want map[string]State
	}{
		{
			name: "un process nomme",
			args: []string{"worker_1"},
			want: map[string]State{"web": Running, "worker_0": Running, "worker_1": Stopped, "worker_2": Running},
		},
		{
			name: "un programme entier avec :*",
			args: []string{"worker:*"},
			want: map[string]State{"web": Running, "worker_0": Stopped, "worker_1": Stopped, "worker_2": Stopped},
		},
		{
			name: "all",
			args: []string{"all"},
			want: map[string]State{"web": Stopped, "worker_0": Stopped, "worker_1": Stopped, "worker_2": Stopped},
		},
		{
			name: "plusieurs noms",
			args: []string{"web", "worker_0"},
			want: map[string]State{"web": Stopped, "worker_0": Stopped, "worker_1": Running, "worker_2": Running},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mgr := newMgrTest(t, nil, mgrConfig("web", 1), mgrConfig("worker", 3))
			if err := mgr.Start([]string{"all"}); err != nil {
				t.Fatalf("Start() returned an unexpected error: %v", err)
			}

			if err := mgr.Stop(tt.args); err != nil {
				t.Fatalf("Stop(%v) returned an unexpected error: %v", tt.args, err)
			}
			mgrExpectStates(t, mgr, tt.want)
		})
	}
}

func TestManagerStopEmpty(t *testing.T) {
	mgr := newMgrTest(t, nil, mgrConfig("web", 1))
	if err := mgr.Start([]string{"web"}); err != nil {
		t.Fatalf("Start() returned an unexpected error: %v", err)
	}

	if err := mgr.Stop(nil); err != nil {
		t.Errorf("Stop(nil) returned an unexpected error: %v", err)
	}
	mgrExpectStates(t, mgr, map[string]State{"web": Running})
}

func TestManagerStopNotRunning(t *testing.T) {
	t.Run("process nomme explicitement : erreur", func(t *testing.T) {
		mgr := newMgrTest(t, nil, mgrConfig("web", 1))

		err := mgr.Stop([]string{"web"})
		if !errors.Is(err, ErrNotRunning) {
			t.Errorf("Stop() error = %v; want it to wrap %v", err, ErrNotRunning)
		}
	})

	t.Run("via :* : ignore, les autres s'arretent", func(t *testing.T) {
		mgr := newMgrTest(t, nil, mgrConfig("worker", 3))
		if err := mgr.Start([]string{"worker_1"}); err != nil {
			t.Fatalf("Start() returned an unexpected error: %v", err)
		}

		if err := mgr.Stop([]string{"worker:*"}); err != nil {
			t.Fatalf("Stop(worker:*) returned an unexpected error: %v", err)
		}
		mgrExpectStates(t, mgr, map[string]State{"worker_0": Stopped, "worker_1": Stopped, "worker_2": Stopped})
	})

	t.Run("via all, rien ne tourne : pas d'erreur", func(t *testing.T) {
		mgr := newMgrTest(t, nil, mgrConfig("web", 1), mgrConfig("worker", 2))

		if err := mgr.Stop([]string{"all"}); err != nil {
			t.Errorf("Stop(all) returned an unexpected error: %v", err)
		}
	})

	t.Run("process deja arrete par un Stop precedent", func(t *testing.T) {
		mgr := newMgrTest(t, nil, mgrConfig("web", 1))
		if err := mgr.Start([]string{"web"}); err != nil {
			t.Fatalf("Start() returned an unexpected error: %v", err)
		}
		if err := mgr.Stop([]string{"web"}); err != nil {
			t.Fatalf("first Stop() returned an unexpected error: %v", err)
		}

		if err := mgr.Stop([]string{"web"}); !errors.Is(err, ErrNotRunning) {
			t.Errorf("second Stop() error = %v; want it to wrap %v", err, ErrNotRunning)
		}
	})
}

func TestManagerStopErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want error
	}{
		{"process inconnu", []string{"ghost"}, ErrNoSuchProcess},
		{"programme inconnu", []string{"ghost:*"}, ErrNoSuchProgram},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mgr := newMgrTest(t, nil, mgrConfig("web", 1))
			if err := mgr.Start([]string{"web"}); err != nil {
				t.Fatalf("Start() returned an unexpected error: %v", err)
			}

			err := mgr.Stop(tt.args)
			if !errors.Is(err, tt.want) {
				t.Errorf("Stop(%v) error = %v; want it to wrap %v", tt.args, err, tt.want)
			}
			mgrExpectStates(t, mgr, map[string]State{"web": Running})
		})
	}
}

// Un nom invalide n'empeche pas d'arreter les autres.
func TestManagerStopPartialErrors(t *testing.T) {
	mgr := newMgrTest(t, nil, mgrConfig("web", 1), mgrConfig("worker", 2))
	if err := mgr.Start([]string{"all"}); err != nil {
		t.Fatalf("Start() returned an unexpected error: %v", err)
	}

	err := mgr.Stop([]string{"ghost", "web"})
	if !errors.Is(err, ErrNoSuchProcess) {
		t.Errorf("Stop() error = %v; want it to wrap %v", err, ErrNoSuchProcess)
	}
	mgrExpectStates(t, mgr, map[string]State{"web": Stopped, "worker_0": Running, "worker_1": Running})
}

func TestManagerStartAfterStop(t *testing.T) {
	mgr := newMgrTest(t, nil, mgrConfig("web", 1))

	if err := mgr.Start([]string{"web"}); err != nil {
		t.Fatalf("Start() returned an unexpected error: %v", err)
	}
	pid := mgrPIDs(mgr)["web"]
	if err := mgr.Stop([]string{"web"}); err != nil {
		t.Fatalf("Stop() returned an unexpected error: %v", err)
	}
	if err := mgr.Start([]string{"web"}); err != nil {
		t.Fatalf("second Start() returned an unexpected error: %v", err)
	}

	mgrExpectStates(t, mgr, map[string]State{"web": Running})
	if got := mgrPIDs(mgr)["web"]; got == pid {
		t.Errorf("web kept PID %d after a stop and start; want a new process", pid)
	}
}

// Stop arrete les process en parallele : 3 process qui ignorent SIGTERM et
// attendent 1 s avant le SIGKILL doivent s'arreter en ~1 s, pas en ~3 s.
func TestManagerStopIsParallel(t *testing.T) {
	mgr := newMgrTest(t, nil, mgrStubbornConfig("stubborn", 3))

	if err := mgr.Start([]string{"all"}); err != nil {
		t.Fatalf("Start() returned an unexpected error: %v", err)
	}
	time.Sleep(200 * time.Millisecond) // laisse le shell installer son trap

	begin := time.Now()
	if err := mgr.Stop([]string{"all"}); err != nil {
		t.Fatalf("Stop() returned an unexpected error: %v", err)
	}
	if elapsed := time.Since(begin); elapsed > 2500*time.Millisecond {
		t.Errorf("Stop() took %v; want about 1s (processes must be stopped in parallel)", elapsed)
	}
	mgrExpectStates(t, mgr, map[string]State{"stubborn_0": Stopped, "stubborn_1": Stopped, "stubborn_2": Stopped})
}

// A lancer avec -race : Status, Start et Stop en meme temps.
func TestManagerConcurrentAccess(t *testing.T) {
	mgr := newMgrTest(t, nil, mgrConfig("web", 1), mgrConfig("worker", 3))

	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_ = mgr.Status()
			}
		}()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		for j := 0; j < 5; j++ {
			_ = mgr.Start([]string{"all"})
			_ = mgr.Stop([]string{"all"})
		}
	}()
	wg.Wait()
}

// ============================ Restart ============================

func TestManagerRestart(t *testing.T) {
	tests := []struct {
		name        string
		args        []string
		wantChanged []string // process dont le PID doit changer
	}{
		{"un process nomme", []string{"worker_1"}, []string{"worker_1"}},
		{"un programme avec :*", []string{"worker:*"}, []string{"worker_0", "worker_1", "worker_2"}},
		{"all", []string{"all"}, []string{"web", "worker_0", "worker_1", "worker_2"}},
		{"doublons : un seul redemarrage", []string{"web", "web", "web:*"}, []string{"web"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mgr := newMgrTest(t, nil, mgrConfig("web", 1), mgrConfig("worker", 3))
			if err := mgr.Start([]string{"all"}); err != nil {
				t.Fatalf("Start() returned an unexpected error: %v", err)
			}
			before := mgrPIDs(mgr)

			if err := mgr.Restart(tt.args); err != nil {
				t.Fatalf("Restart(%v) returned an unexpected error: %v", tt.args, err)
			}

			mgrExpectStates(t, mgr, map[string]State{
				"web": Running, "worker_0": Running, "worker_1": Running, "worker_2": Running,
			})
			after := mgrPIDs(mgr)
			for name, pid := range before {
				changed := slices.Contains(tt.wantChanged, name)
				if changed && after[name] == pid {
					t.Errorf("%s PID is still %d; want a new process", name, pid)
				}
				if !changed && after[name] != pid {
					t.Errorf("%s PID changed from %d to %d; want it untouched", name, pid, after[name])
				}
			}
		})
	}
}

// Redemarrer un process arrete le demarre simplement, sans erreur.
func TestManagerRestartNotRunning(t *testing.T) {
	t.Run("rien ne tourne", func(t *testing.T) {
		mgr := newMgrTest(t, nil, mgrConfig("web", 1), mgrConfig("worker", 2))

		if err := mgr.Restart([]string{"web", "worker:*"}); err != nil {
			t.Fatalf("Restart() returned an unexpected error: %v", err)
		}
		mgrExpectStates(t, mgr, map[string]State{"web": Running, "worker_0": Running, "worker_1": Running})
	})

	t.Run("all avec un melange de process lances et arretes", func(t *testing.T) {
		mgr := newMgrTest(t, nil, mgrConfig("worker", 3))
		if err := mgr.Start([]string{"worker_0"}); err != nil {
			t.Fatalf("Start() returned an unexpected error: %v", err)
		}
		pid := mgrPIDs(mgr)["worker_0"]

		if err := mgr.Restart([]string{"all"}); err != nil {
			t.Fatalf("Restart(all) returned an unexpected error: %v", err)
		}
		mgrExpectStates(t, mgr, map[string]State{"worker_0": Running, "worker_1": Running, "worker_2": Running})
		if got := mgrPIDs(mgr)["worker_0"]; got == pid {
			t.Errorf("worker_0 kept PID %d; want a new process", pid)
		}
	})
}

func TestManagerRestartEmpty(t *testing.T) {
	mgr := newMgrTest(t, nil, mgrConfig("web", 1))
	if err := mgr.Start([]string{"web"}); err != nil {
		t.Fatalf("Start() returned an unexpected error: %v", err)
	}
	pid := mgrPIDs(mgr)["web"]

	if err := mgr.Restart(nil); err != nil {
		t.Errorf("Restart(nil) returned an unexpected error: %v", err)
	}
	if got := mgrPIDs(mgr)["web"]; got != pid {
		t.Errorf("web PID changed from %d to %d; want it untouched", pid, got)
	}
}

func TestManagerRestartErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want error
	}{
		{"process inconnu", []string{"ghost"}, ErrNoSuchProcess},
		{"programme inconnu", []string{"ghost:*"}, ErrNoSuchProgram},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mgr := newMgrTest(t, nil, mgrConfig("web", 1))
			if err := mgr.Start([]string{"web"}); err != nil {
				t.Fatalf("Start() returned an unexpected error: %v", err)
			}
			pid := mgrPIDs(mgr)["web"]

			err := mgr.Restart(tt.args)
			if !errors.Is(err, tt.want) {
				t.Errorf("Restart(%v) error = %v; want it to wrap %v", tt.args, err, tt.want)
			}
			if got := mgrPIDs(mgr)["web"]; got != pid {
				t.Errorf("web PID changed from %d to %d; want it untouched", pid, got)
			}
		})
	}
}

// Un nom invalide n'empeche pas de redemarrer les autres.
func TestManagerRestartPartialErrors(t *testing.T) {
	mgr := newMgrTest(t, nil, mgrConfig("web", 1))
	if err := mgr.Start([]string{"web"}); err != nil {
		t.Fatalf("Start() returned an unexpected error: %v", err)
	}
	pid := mgrPIDs(mgr)["web"]

	err := mgr.Restart([]string{"ghost", "web"})
	if !errors.Is(err, ErrNoSuchProcess) {
		t.Errorf("Restart() error = %v; want it to wrap %v", err, ErrNoSuchProcess)
	}
	mgrExpectStates(t, mgr, map[string]State{"web": Running})
	if got := mgrPIDs(mgr)["web"]; got == pid {
		t.Errorf("web kept PID %d; want a new process", pid)
	}
}

func TestManagerRestartInvalidCommand(t *testing.T) {
	mgr := newMgrTest(t, nil, mgrBadConfig("bad"), mgrConfig("web", 1))

	err := mgr.Restart([]string{"bad", "web"})
	if !errors.Is(err, errUnclosedQuote) {
		t.Errorf("Restart() error = %v; want it to wrap %v", err, errUnclosedQuote)
	}
	mgrExpectStates(t, mgr, map[string]State{"bad": Fatal, "web": Running})
}

func TestManagerRestartWhileShuttingDown(t *testing.T) {
	mgr := newMgrTest(t, nil, mgrConfig("web", 1))

	if err := mgr.Shutdown(); err != nil {
		t.Fatalf("Shutdown() returned an unexpected error: %v", err)
	}

	err := mgr.Restart([]string{"web"})
	if err == nil || !strings.Contains(err.Error(), "shutting down") {
		t.Errorf("Restart() error = %v; want a \"shutting down\" error", err)
	}
	mgrExpectStates(t, mgr, map[string]State{"web": Stopped})
}

// Restart traite les process en parallele : 3 process qui ignorent SIGTERM
// doivent etre redemarres en ~1 s, pas en ~3 s.
func TestManagerRestartIsParallel(t *testing.T) {
	mgr := newMgrTest(t, nil, mgrStubbornConfig("stubborn", 3))

	if err := mgr.Start([]string{"all"}); err != nil {
		t.Fatalf("Start() returned an unexpected error: %v", err)
	}
	time.Sleep(200 * time.Millisecond) // laisse le shell installer son trap
	before := mgrPIDs(mgr)

	begin := time.Now()
	if err := mgr.Restart([]string{"all"}); err != nil {
		t.Fatalf("Restart() returned an unexpected error: %v", err)
	}
	if elapsed := time.Since(begin); elapsed > 2500*time.Millisecond {
		t.Errorf("Restart() took %v; want about 1s (processes must be restarted in parallel)", elapsed)
	}

	mgrExpectStates(t, mgr, map[string]State{"stubborn_0": Running, "stubborn_1": Running, "stubborn_2": Running})
	for name, pid := range mgrPIDs(mgr) {
		if pid == before[name] {
			t.Errorf("%s kept PID %d; want a new process", name, pid)
		}
	}
}

// ============================ Shutdown ============================

func TestManagerShutdownStopsEverything(t *testing.T) {
	mgr := newMgrTest(t, nil, mgrConfig("web", 1), mgrConfig("worker", 3))
	if err := mgr.Start([]string{"all"}); err != nil {
		t.Fatalf("Start() returned an unexpected error: %v", err)
	}

	if err := mgr.Shutdown(); err != nil {
		t.Fatalf("Shutdown() returned an unexpected error: %v", err)
	}

	mgrExpectStates(t, mgr, map[string]State{
		"web": Stopped, "worker_0": Stopped, "worker_1": Stopped, "worker_2": Stopped,
	})
	for name, pid := range mgrPIDs(mgr) {
		if pid != 0 {
			t.Errorf("%s PID = %d after Shutdown(); want 0", name, pid)
		}
	}
}

// Rien ne tourne : pas une erreur (c'est le cas d'un programme jamais demarre).
func TestManagerShutdownNothingRunning(t *testing.T) {
	mgr := newMgrTest(t, nil, mgrConfig("web", 1), mgrConfig("worker", 2))

	if err := mgr.Shutdown(); err != nil {
		t.Errorf("Shutdown() returned an unexpected error: %v", err)
	}
}

func TestManagerShutdownWithoutPrograms(t *testing.T) {
	mgr := newMgrTest(t, nil)

	if err := mgr.Shutdown(); err != nil {
		t.Errorf("Shutdown() returned an unexpected error: %v", err)
	}
}

// Le cas du taskmaster.log : un process qui s'est termine tout seul (EXITED)
// ne doit pas faire echouer le shutdown.
func TestManagerShutdownExitedProcess(t *testing.T) {
	cfg := mgrConfig("short", 1)
	cfg.Cmd = "true"
	mgr := newMgrTest(t, nil, cfg, mgrConfig("web", 1))

	if err := mgr.Start([]string{"all"}); err != nil {
		t.Fatalf("Start() returned an unexpected error: %v", err)
	}
	mgrExpectStates(t, mgr, map[string]State{"short": Exited, "web": Running})

	if err := mgr.Shutdown(); err != nil {
		t.Errorf("Shutdown() returned an unexpected error: %v", err)
	}
	mgrExpectStates(t, mgr, map[string]State{"short": Exited, "web": Stopped})
}

func TestManagerShutdownTwice(t *testing.T) {
	mgr := newMgrTest(t, nil, mgrConfig("web", 1))
	if err := mgr.Start([]string{"web"}); err != nil {
		t.Fatalf("Start() returned an unexpected error: %v", err)
	}

	if err := mgr.Shutdown(); err != nil {
		t.Fatalf("first Shutdown() returned an unexpected error: %v", err)
	}

	done := make(chan error, 1)
	go func() { done <- mgr.Shutdown() }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("second Shutdown() returned an unexpected error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("second Shutdown() did not return")
	}
}

// Plusieurs Shutdown en meme temps (signal + fin du shell) : un seul arret,
// et chaque appel ne rend la main qu'une fois TOUT arrete. A lancer avec -race.
func TestManagerShutdownConcurrent(t *testing.T) {
	mgr := newMgrTest(t, nil, mgrStubbornConfig("stubborn", 2))
	if err := mgr.Start([]string{"all"}); err != nil {
		t.Fatalf("Start() returned an unexpected error: %v", err)
	}
	time.Sleep(200 * time.Millisecond) // laisse le shell installer son trap

	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Go(func() {
			if err := mgr.Shutdown(); err != nil {
				t.Errorf("Shutdown() returned an unexpected error: %v", err)
			}
			for name, state := range mgrStates(mgr) {
				if state != Stopped {
					t.Errorf("%s state = %v when Shutdown() returned; want %v", name, state, Stopped)
				}
			}
		})
	}
	wg.Wait()
}

// Une erreur pendant l'arret d'un programme est remontee, mais les autres
// programmes sont quand meme arretes, et un second appel renvoie la meme erreur.
func TestManagerShutdownError(t *testing.T) {
	mgr := newMgrTest(t, nil, mgrConfig("web", 1), mgrConfig("worker", 2))
	m := mgr.(*manager)

	if err := mgr.Start([]string{"worker:*"}); err != nil {
		t.Fatalf("Start() returned an unexpected error: %v", err)
	}

	// Un process "RUNNING" dont le signal echoue : un os.Process jamais
	// initialise renvoie "process not initialized" (et non ErrProcessDone).
	web := m.processes["web"]
	web.mutex.Lock()
	web.state = Running
	web.pid = -1 
	web.cmd = &exec.Cmd{Process: &os.Process{}}
	web.done = make(chan struct{})
	web.mutex.Unlock()

	err := mgr.Shutdown()
	if err == nil {
		t.Fatal("Shutdown() returned no error; want the signal failure")
	}
	if !strings.Contains(err.Error(), "shutdown web") {
		t.Errorf("Shutdown() error %q does not mention %q", err, "shutdown web")
	}
	if strings.Contains(err.Error(), "worker") {
		t.Errorf("Shutdown() error %q should only concern the failing program", err)
	}
	mgrExpectStates(t, mgr, map[string]State{"worker_0": Stopped, "worker_1": Stopped})

	again := mgr.Shutdown()
	if again == nil || again.Error() != err.Error() {
		t.Errorf("second Shutdown() error = %v; want the same as the first: %v", again, err)
	}
}

func TestManagerShutdownLogs(t *testing.T) {
	var buf bytes.Buffer
	log := logger.New(&buf, logger.Debug)

	mgr := newMgrTest(t, log, mgrConfig("web", 1), mgrConfig("worker", 2))
	if err := mgr.Start([]string{"all"}); err != nil {
		t.Fatalf("Start() returned an unexpected error: %v", err)
	}
	if err := mgr.Shutdown(); err != nil {
		t.Fatalf("Shutdown() returned an unexpected error: %v", err)
	}

	if out := buf.String(); !strings.Contains(out, "shutdown: stopping 2 program(s)") {
		t.Errorf("log = %q; want a \"shutdown: stopping 2 program(s)\" line", out)
	}
}