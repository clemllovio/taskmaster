package manager

import (
	"bytes"
	"strings"
	"testing"

	"taskmaster/logger"
)

var allStates = []State{Stopped, Starting, Running, Backoff, Stopping, Exited, Fatal}

// Les valeurs affichees par `status` et documentees dans le README.
func TestStateValues(t *testing.T) {
	tests := []struct {
		state State
		want  string
	}{
		{Stopped, "STOPPED"},
		{Starting, "STARTING"},
		{Running, "RUNNING"},
		{Backoff, "BACKOFF"},
		{Stopping, "STOPPING"},
		{Exited, "EXITED"},
		{Fatal, "FATAL"},
	}

	for _, tt := range tests {
		if string(tt.state) != tt.want {
			t.Errorf("state = %q; want %q", tt.state, tt.want)
		}
	}
}

// Matrice complete : pour chaque etat, la liste EXACTE des transitions autorisees.
// Toute paire absente de cette table doit etre refusee.
func TestCanTransition(t *testing.T) {
	allowed := map[State][]State{
		Stopped:  {Starting},
		Starting: {Running, Backoff, Fatal, Stopping},
		Running:  {Stopping, Exited},
		Backoff:  {Starting, Stopped},
		Stopping: {Stopped},
		Exited:   {Starting},
		Fatal:    {Starting},
	}

	for _, from := range allStates {
		for _, to := range allStates {
			want := false
			for _, ok := range allowed[from] {
				if ok == to {
					want = true
					break
				}
			}

			t.Run(string(from)+"->"+string(to), func(t *testing.T) {
				if got := canTransition(from, to); got != want {
					t.Errorf("canTransition(%v, %v) = %v; want %v", from, to, got, want)
				}
			})
		}
	}
}

func TestCanTransitionUnknownState(t *testing.T) {
	unknown := State("NAWAK")

	for _, s := range allStates {
		if canTransition(unknown, s) {
			t.Errorf("canTransition(%q, %v) = true; want false", unknown, s)
		}
		if canTransition(s, unknown) {
			t.Errorf("canTransition(%v, %q) = true; want false", s, unknown)
		}
	}
	if canTransition(State(""), Starting) {
		t.Error("canTransition(\"\", Starting) = true; want false")
	}
}

// Aucun etat ne peut "transitionner" vers lui-meme.
func TestCanTransitionSameState(t *testing.T) {
	for _, s := range allStates {
		if canTransition(s, s) {
			t.Errorf("canTransition(%v, %v) = true; want false", s, s)
		}
	}
}

// Les etats par lesquels un process passe pendant son cycle de vie reel.
func TestCanTransitionNominalLifecycles(t *testing.T) {
	paths := []struct {
		name string
		path []State
	}{
		{"demarrage puis arret", []State{Stopped, Starting, Running, Stopping, Stopped}},
		{"sortie spontanee", []State{Stopped, Starting, Running, Exited}},
		{"echec puis retry reussi", []State{Stopped, Starting, Backoff, Starting, Running}},
		{"echec jusqu'a FATAL", []State{Stopped, Starting, Backoff, Starting, Fatal}},
		{"FATAL direct (startretries=0)", []State{Stopped, Starting, Fatal}},
		{"relance depuis FATAL", []State{Fatal, Starting, Running}},
		{"relance apres EXITED", []State{Exited, Starting, Running}},
		{"arret pendant le demarrage", []State{Starting, Stopping, Stopped}},
		{"arret pendant le backoff", []State{Backoff, Stopped}},
		{"autorestart apres sortie", []State{Running, Exited, Starting, Running}},
	}

	for _, tt := range paths {
		t.Run(tt.name, func(t *testing.T) {
			for i := 0; i+1 < len(tt.path); i++ {
				from, to := tt.path[i], tt.path[i+1]
				if !canTransition(from, to) {
					t.Errorf("transition %v -> %v refusee", from, to)
				}
			}
		})
	}
}

func TestSetStateLocked(t *testing.T) {
	t.Run("transition valide change l'etat", func(t *testing.T) {
		p := &Process{state: Stopped}

		if ok := p.setStateLocked(Starting); !ok {
			t.Fatal("setStateLocked(Starting) = false; want true")
		}
		if p.state != Starting {
			t.Errorf("state = %v; want %v", p.state, Starting)
		}
	})

	t.Run("transition invalide laisse l'etat inchange", func(t *testing.T) {
		p := &Process{state: Stopped}

		if ok := p.setStateLocked(Running); ok {
			t.Fatal("setStateLocked(Running) = true; want false")
		}
		if p.state != Stopped {
			t.Errorf("state = %v; want %v (inchange)", p.state, Stopped)
		}
	})

	t.Run("meme etat toujours refuse", func(t *testing.T) {
		for _, s := range allStates {
			p := &Process{state: s}
			if p.setStateLocked(s) {
				t.Errorf("setStateLocked(%v) depuis %v = true; want false", s, s)
			}
			if p.state != s {
				t.Errorf("state = %v; want %v", p.state, s)
			}
		}
	})

	t.Run("enchainement complet", func(t *testing.T) {
		p := &Process{state: Stopped}

		for _, next := range []State{Starting, Running, Stopping, Stopped} {
			if ok := p.setStateLocked(next); !ok {
				t.Fatalf("setStateLocked(%v) refuse depuis %v", next, p.state)
			}
		}
		if p.state != Stopped {
			t.Errorf("state final = %v; want %v", p.state, Stopped)
		}
	})
}

func TestSetStateLockedLogs(t *testing.T) {
	t.Run("transition refusee loggue un warn", func(t *testing.T) {
		var buf bytes.Buffer
		p := &Process{Name: "web", state: Stopped, log: logger.New(&buf, logger.Debug)}

		p.setStateLocked(Running)

		out := buf.String()
		for _, want := range []string{"[WARN]", "web", "STOPPED", "RUNNING"} {
			if !strings.Contains(out, want) {
				t.Errorf("log = %q; want it to contain %q", out, want)
			}
		}
	})

	t.Run("transition valide loggue un debug", func(t *testing.T) {
		var buf bytes.Buffer
		p := &Process{Name: "web", state: Stopped, log: logger.New(&buf, logger.Debug)}

		p.setStateLocked(Starting)

		out := buf.String()
		for _, want := range []string{"[DEBUG]", "web", "STOPPED", "STARTING"} {
			if !strings.Contains(out, want) {
				t.Errorf("log = %q; want it to contain %q", out, want)
			}
		}
		if strings.Contains(out, "[WARN]") {
			t.Errorf("log = %q; a valid transition must not warn", out)
		}
	})

	t.Run("transition valide silencieuse au niveau info", func(t *testing.T) {
		var buf bytes.Buffer
		p := &Process{Name: "web", state: Stopped, log: logger.New(&buf, logger.Info)}

		p.setStateLocked(Starting)

		if buf.Len() != 0 {
			t.Errorf("log = %q; want empty at Info level", buf.String())
		}
	})

	t.Run("sans logger : pas de panic", func(t *testing.T) {
		p := &Process{state: Stopped} // log == nil

		p.setStateLocked(Starting) // valide
		p.setStateLocked(Stopped)  // invalide
	})
}