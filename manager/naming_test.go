package manager

import (
	"testing"
	"time"
	"errors"
)

func TestProcessName(t *testing.T) {
	tests := []struct {
		name     string
		progName string
		index    int
		numprocs int
		want     string
	}{
		{"un seul process : nom brut", "web", 0, 1, "web"},
		{"numprocs zero : nom brut", "web", 0, 0, "web"},
		{"numprocs negatif : nom brut", "web", 0, -3, "web"},
		{"un seul process ignore l'index", "web", 5, 1, "web"},
		{"deux process, premier", "worker", 0, 2, "worker_0"},
		{"deux process, dernier", "worker", 1, 2, "worker_1"},
		{"plusieurs process, index eleve", "worker", 9, 10, "worker_9"},
		{"index a plusieurs chiffres", "worker", 12, 20, "worker_12"},
		{"nom contenant deja un underscore", "my_app", 1, 3, "my_app_1"},
		{"nom vide, un process", "", 0, 1, ""},
		{"nom vide, plusieurs process", "", 2, 3, "_2"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := processName(tt.progName, tt.index, tt.numprocs)
			if got != tt.want {
				t.Errorf("processName(%q, %d, %d) = %q; want %q",
					tt.progName, tt.index, tt.numprocs, got, tt.want)
			}
		})
	}
}

// Les noms generes pour un meme programme doivent etre uniques :
// le manager les utilise comme cles de sa map `processes`.
func TestProcessNameUnique(t *testing.T) {
	const numprocs = 25

	seen := make(map[string]int, numprocs)
	for i := 0; i < numprocs; i++ {
		name := processName("worker", i, numprocs)
		if prev, ok := seen[name]; ok {
			t.Fatalf("nom %q genere pour les index %d et %d", name, prev, i)
		}
		seen[name] = i
	}
}

func TestManagerStartWhileStopping(t *testing.T) {
	mgr := newMgrTest(t, nil, mgrStubbornConfig("s", 1))
	if err := mgr.Start([]string{"s"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)

	go func() { _ = mgr.Stop([]string{"s"}) }()
	mgrExpectStates(t, mgr, map[string]State{"s": Stopping})

	if err := mgr.Start([]string{"s"}); !errors.Is(err, ErrStopping) {
		t.Errorf("Start() error = %v; want %v", err, ErrStopping)
	}
}