package manager

import (
	"slices"
	"testing"
)

func TestMock_Status(t *testing.T) {
	m := NewMock()
	st := m.Status()

	var names []string
	for _, s := range st {
		names = append(names, s.Name)
	}
	want := []string{"cron", "nginx", "worker_0", "worker_1"}
	if !slices.Equal(names, want) {
		t.Fatalf("noms = %q, attendu %q (triés)", names, want)
	}

	// Les états de départ
	wantStates := []State{Fatal, Running, Stopped, Stopped}
	for i, s := range st {
		if s.State != wantStates[i] {
			t.Errorf("%s : état %s, attendu %s", s.Name, s.State, wantStates[i])
		}
	}
	if st[1].PID <= 0 {
		t.Errorf("nginx : PID = %d, attendu > 0", st[1].PID)
	}

	// Modifier le résultat ne doit pas modifier le mock
	st[0].State = Running
	if m.Status()[0].State != Fatal {
		t.Error("modifier le résultat de Status() a modifié l'état interne du mock")
	}
}

// Le tri doit être stable d'un appel à l'autre (l'ordre d'une map ne l'est pas).
func TestMock_StatusAlwaysSorted(t *testing.T) {
	m := NewMock()
	first := m.Status()
	for i := 0; i < 50; i++ {
		if !slices.Equal(m.Status(), first) {
			t.Fatal("l'ordre de Status() change d'un appel à l'autre")
		}
	}
}