package manager

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"taskmaster/config"
)

// Un manager avec trois programmes, sans rien demarrer :
//
//	api    -> api_0, api_1
//	web    -> web          (numprocs = 1 : le process porte le nom du programme)
//	worker -> worker_0, worker_1, worker_2
func newTargetsManager(t *testing.T) *manager {
	t.Helper()

	mgr, err := New([]config.ProgramConfig{
		{Name: "web", NumProcs: 1},
		{Name: "worker", NumProcs: 3},
		{Name: "api", NumProcs: 2},
	}, nil)
	if err != nil {
		t.Fatalf("New() returned an unexpected error: %v", err)
	}

	return mgr.(*manager)
}

func targetNames(targets []target) []string {
	var names []string
	for _, tg := range targets {
		names = append(names, tg.process.Name)
	}
	return names
}

// Noms des cibles marquees explicit, dans l'ordre des cibles.
func explicitNames(targets []target) []string {
	var names []string
	for _, tg := range targets {
		if tg.explicit {
			names = append(names, tg.process.Name)
		}
	}
	return names
}

func TestGetTargetsProcess(t *testing.T) {
	m := newTargetsManager(t)

	targets, errs := m.getTargets([]string{"web"})
	if len(errs) != 0 {
		t.Fatalf("getTargets() errors = %v; want none", errs)
	}
	if len(targets) != 1 {
		t.Fatalf("getTargets() returned %d targets; want 1", len(targets))
	}
	if !targets[0].explicit {
		t.Error("a process named explicitly must be marked explicit")
	}
	if targets[0].process != m.processes["web"] {
		t.Error("target does not point to the manager's own *Process")
	}
}

func TestGetTargetsProcessOfMultiProcProgram(t *testing.T) {
	m := newTargetsManager(t)

	targets, errs := m.getTargets([]string{"worker_1"})
	if len(errs) != 0 {
		t.Fatalf("getTargets() errors = %v; want none", errs)
	}
	if got := targetNames(targets); !slices.Equal(got, []string{"worker_1"}) {
		t.Errorf("targets = %v; want [worker_1]", got)
	}
}

func TestGetTargetsProgramGlob(t *testing.T) {
	tests := []struct {
		name string
		arg  string
		want []string
	}{
		{"programme a plusieurs process", "worker:*", []string{"worker_0", "worker_1", "worker_2"}},
		{"programme a un seul process", "web:*", []string{"web"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newTargetsManager(t)

			targets, errs := m.getTargets([]string{tt.arg})
			if len(errs) != 0 {
				t.Fatalf("getTargets() errors = %v; want none", errs)
			}
			if got := targetNames(targets); !slices.Equal(got, tt.want) {
				t.Errorf("targets = %v; want %v", got, tt.want)
			}
			if got := explicitNames(targets); len(got) != 0 {
				t.Errorf("explicit targets = %v; want none (glob is not explicit)", got)
			}
		})
	}
}

func TestGetTargetsAll(t *testing.T) {
	m := newTargetsManager(t)

	targets, errs := m.getTargets([]string{"all"})
	if len(errs) != 0 {
		t.Fatalf("getTargets() errors = %v; want none", errs)
	}

	// Programmes tries par nom : api, web, worker.
	want := []string{"api_0", "api_1", "web", "worker_0", "worker_1", "worker_2"}
	if got := targetNames(targets); !slices.Equal(got, want) {
		t.Errorf("targets = %v; want %v", got, want)
	}
	if got := explicitNames(targets); len(got) != 0 {
		t.Errorf("explicit targets = %v; want none (all is not explicit)", got)
	}
}

func TestGetTargetsAllWithoutPrograms(t *testing.T) {
	mgr, err := New(nil, nil)
	if err != nil {
		t.Fatalf("New() returned an unexpected error: %v", err)
	}

	targets, errs := mgr.(*manager).getTargets([]string{"all"})
	if len(targets) != 0 || len(errs) != 0 {
		t.Errorf("getTargets() = %v, %v; want nothing", targetNames(targets), errs)
	}
}

func TestGetTargetsEmpty(t *testing.T) {
	m := newTargetsManager(t)

	for name, input := range map[string][]string{"nil": nil, "vide": {}} {
		t.Run(name, func(t *testing.T) {
			targets, errs := m.getTargets(input)
			if len(targets) != 0 || len(errs) != 0 {
				t.Errorf("getTargets(%v) = %v, %v; want nothing", input, targetNames(targets), errs)
			}
		})
	}
}

// Les cibles suivent l'ordre demande, pas l'ordre alphabetique.
func TestGetTargetsKeepsRequestedOrder(t *testing.T) {
	m := newTargetsManager(t)

	targets, errs := m.getTargets([]string{"worker_2", "web", "api_0"})
	if len(errs) != 0 {
		t.Fatalf("getTargets() errors = %v; want none", errs)
	}
	if got, want := targetNames(targets), []string{"worker_2", "web", "api_0"}; !slices.Equal(got, want) {
		t.Errorf("targets = %v; want %v", got, want)
	}
}

func TestGetTargetsDuplicates(t *testing.T) {
	tests := []struct {
		name         string
		args         []string
		wantNames    []string
		wantExplicit []string
	}{
		{
			name:         "meme process deux fois",
			args:         []string{"web", "web"},
			wantNames:    []string{"web"},
			wantExplicit: []string{"web"},
		},
		{
			name:         "meme glob deux fois",
			args:         []string{"worker:*", "worker:*"},
			wantNames:    []string{"worker_0", "worker_1", "worker_2"},
			wantExplicit: nil,
		},
		{
			name:         "all deux fois",
			args:         []string{"all", "all"},
			wantNames:    []string{"api_0", "api_1", "web", "worker_0", "worker_1", "worker_2"},
			wantExplicit: nil,
		},
		{
			name:         "glob puis process : le process devient explicite",
			args:         []string{"worker:*", "worker_1"},
			wantNames:    []string{"worker_0", "worker_1", "worker_2"},
			wantExplicit: []string{"worker_1"},
		},
		{
			name:         "process puis glob : le process reste explicite et en premier",
			args:         []string{"worker_1", "worker:*"},
			wantNames:    []string{"worker_1", "worker_0", "worker_2"},
			wantExplicit: []string{"worker_1"},
		},
		{
			name:         "all puis process : le process devient explicite",
			args:         []string{"all", "web"},
			wantNames:    []string{"api_0", "api_1", "web", "worker_0", "worker_1", "worker_2"},
			wantExplicit: []string{"web"},
		},
		{
			name:         "process puis all : le process reste explicite et en premier",
			args:         []string{"web", "all"},
			wantNames:    []string{"web", "api_0", "api_1", "worker_0", "worker_1", "worker_2"},
			wantExplicit: []string{"web"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newTargetsManager(t)

			targets, errs := m.getTargets(tt.args)
			if len(errs) != 0 {
				t.Fatalf("getTargets(%v) errors = %v; want none", tt.args, errs)
			}
			if got := targetNames(targets); !slices.Equal(got, tt.wantNames) {
				t.Errorf("targets = %v; want %v", got, tt.wantNames)
			}
			if got := explicitNames(targets); !slices.Equal(got, tt.wantExplicit) {
				t.Errorf("explicit targets = %v; want %v", got, tt.wantExplicit)
			}
		})
	}
}

func TestGetTargetsErrors(t *testing.T) {
	tests := []struct {
		name string
		arg  string
		want error
	}{
		{"process inconnu", "ghost", ErrNoSuchProcess},
		{"index hors limites", "worker_9", ErrNoSuchProcess},
		{"nom de programme a plusieurs process, sans :*", "worker", ErrNoSuchProcess},
		{"all est sensible a la casse", "ALL", ErrNoSuchProcess},
		{"nom vide", "", ErrNoSuchProcess},
		{"programme inconnu", "ghost:*", ErrNoSuchProgram},
		{"glob sans nom de programme", ":*", ErrNoSuchProgram},
		{"all n'est pas un programme", "all:*", ErrNoSuchProgram},
		{"glob sensible a la casse", "WEB:*", ErrNoSuchProgram},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newTargetsManager(t)

			targets, errs := m.getTargets([]string{tt.arg})
			if len(targets) != 0 {
				t.Errorf("targets = %v; want none", targetNames(targets))
			}
			if len(errs) != 1 {
				t.Fatalf("getTargets(%q) returned %d errors (%v); want 1", tt.arg, len(errs), errs)
			}
			if !errors.Is(errs[0], tt.want) {
				t.Errorf("error = %v; want it to wrap %v", errs[0], tt.want)
			}
			if !strings.Contains(errs[0].Error(), `"`+tt.arg+`"`) && tt.arg != ":*" {
				// Le message cite le nom fautif (le glob est cite sans son ":*").
				if !strings.Contains(errs[0].Error(), strings.TrimSuffix(tt.arg, ":*")) {
					t.Errorf("error %q does not mention %q", errs[0], tt.arg)
				}
			}
		})
	}
}

// Une erreur sur un nom n'empeche pas de traiter les autres.
func TestGetTargetsPartialErrors(t *testing.T) {
	m := newTargetsManager(t)

	targets, errs := m.getTargets([]string{"ghost", "web", "nope:*", "worker_0"})

	if got, want := targetNames(targets), []string{"web", "worker_0"}; !slices.Equal(got, want) {
		t.Errorf("targets = %v; want %v", got, want)
	}
	if len(errs) != 2 {
		t.Fatalf("got %d errors (%v); want 2", len(errs), errs)
	}

	joined := errors.Join(errs...)
	if !errors.Is(joined, ErrNoSuchProcess) {
		t.Errorf("errors %v do not include %v", errs, ErrNoSuchProcess)
	}
	if !errors.Is(joined, ErrNoSuchProgram) {
		t.Errorf("errors %v do not include %v", errs, ErrNoSuchProgram)
	}
}

// getTargets prend le mutex du manager : a lancer avec -race.
func TestGetTargetsConcurrent(t *testing.T) {
	m := newTargetsManager(t)

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			targets, errs := m.getTargets([]string{"all", "ghost"})
			if len(targets) != 6 || len(errs) != 1 {
				t.Errorf("got %d targets and %d errors; want 6 and 1", len(targets), len(errs))
			}
		}()
	}
	wg.Wait()
}