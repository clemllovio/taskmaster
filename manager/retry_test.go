package manager

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"taskmaster/config"
)

// Le delai par defaut, capture AVANT que init() ne le remplace.
var retryDefaultBackoffDelay = backoffDelay

// Backoff court pendant les tests. Modifie une seule fois, ici : le changer
// pendant un test ferait courir -race avec les goroutines des tests precedents.
func init() {
	backoffDelay = func(retry int) time.Duration {
		return time.Duration(retry) * 100 * time.Millisecond
	}
}

// ============================ Helpers ============================

// retryProcess cree un process isole des autres mecanismes (pas d'autorestart)
// et garantit qu'il ne survit pas au test.
func retryProcess(t *testing.T, cfg config.ProgramConfig) *Process {
	t.Helper()

	cfg.AutoRestart = config.RestartNever
	cfg.Umask = -1
	if cfg.StopSignal == "" {
		cfg.StopSignal = config.SigTerm
	}
	if cfg.StopWaitSecs == 0 {
		cfg.StopWaitSecs = 2
	}
	if cfg.ExitCodes == nil {
		cfg.ExitCodes = []int{0}
	}

	procs, err := newProcesses("test", cfg, nil)
	if err != nil {
		t.Fatalf("newProcesses() returned an unexpected error: %v", err)
	}
	p := procs[0]
	t.Cleanup(func() { _ = p.Stop() })

	return p
}

func retryState(p *Process) State {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	return p.state
}

func retryCount(p *Process) int {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	return p.startRetryCount
}

func retryWaitState(t *testing.T, p *Process, want State, timeout time.Duration) {
	t.Helper()

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if retryState(p) == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timeout: state = %v; want %v", retryState(p), want)
}

// retryObserve releve les etats successifs (sans repetition) jusqu'a `until`.
func retryObserve(t *testing.T, p *Process, until State, timeout time.Duration) []State {
	t.Helper()

	var seen []State
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		s := retryState(p)
		if len(seen) == 0 || seen[len(seen)-1] != s {
			seen = append(seen, s)
		}
		if s == until {
			return seen
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timeout: states seen = %v; want to reach %v", seen, until)
	return nil
}

func retryLaunchFile(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "launches.txt")
}

// Nombre de lignes ecrites dans le fichier = nombre de lancements reels.
func retryLaunches(t *testing.T, file string) int {
	t.Helper()

	data, err := os.ReadFile(file)
	if err != nil {
		if os.IsNotExist(err) {
			return 0
		}
		t.Fatalf("read %s: %v", file, err)
	}
	content := strings.TrimSpace(string(data))
	if content == "" {
		return 0
	}
	return len(strings.Split(content, "\n"))
}

// Commande qui note son lancement dans `file` puis sort avec `code`.
func retryExitCmd(file string, code string) string {
	return "sh -c 'echo x >> " + file + "; exit " + code + "'"
}

// ============================ backoffDelay ============================

func TestDefaultBackoffDelay(t *testing.T) {
	tests := []struct {
		retry int
		want  time.Duration
	}{
		{1, 1 * time.Second},
		{2, 2 * time.Second},
		{3, 3 * time.Second},
		{10, 10 * time.Second},
	}

	for _, tt := range tests {
		if got := retryDefaultBackoffDelay(tt.retry); got != tt.want {
			t.Errorf("default backoffDelay(%d) = %v; want %v", tt.retry, got, tt.want)
		}
	}
}

// ============================ handleStartFailureLocked ============================

func TestHandleStartFailureLocked(t *testing.T) {
	tests := []struct {
		name        string
		retries     int
		countBefore int
		wantState   State
		wantCount   int
		wantBackoff bool
	}{
		{"startretries 0 : FATAL tout de suite", 0, 0, Fatal, 1, false},
		{"premier echec, retries restants", 3, 0, Backoff, 1, true},
		{"dernier retry autorise", 3, 2, Backoff, 3, true},
		{"retries epuises", 3, 3, Fatal, 4, false},
		{"compteur deja depasse", 2, 5, Fatal, 6, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := &Process{
				Name:            "test",
				state:           Starting,
				startRetryCount: tt.countBefore,
				Cfg:             config.ProgramConfig{StartRetries: tt.retries},
			}

			p.mutex.Lock()
			p.handleStartFailureLocked()
			gotState := p.state
			gotCount := p.startRetryCount
			hasCancel := p.backoffCancel != nil
			p.cancelBackoffLocked() // evite que le backoff ne relance un process
			p.mutex.Unlock()

			if gotState != tt.wantState {
				t.Errorf("state = %v; want %v", gotState, tt.wantState)
			}
			if gotCount != tt.wantCount {
				t.Errorf("startRetryCount = %d; want %d", gotCount, tt.wantCount)
			}
			if hasCancel != tt.wantBackoff {
				t.Errorf("backoff scheduled = %v; want %v", hasCancel, tt.wantBackoff)
			}
		})
	}
}

// ============================ cancelBackoffLocked ============================

func TestCancelBackoffLocked(t *testing.T) {
	t.Run("sans backoff en cours : ne fait rien", func(t *testing.T) {
		p := &Process{}

		p.mutex.Lock()
		p.cancelBackoffLocked()
		p.mutex.Unlock()

		if p.backoffCancel != nil {
			t.Errorf("backoffCancel = %#v; want nil", p.backoffCancel)
		}
	})

	t.Run("ferme le canal et le remet a nil", func(t *testing.T) {
		cancel := make(chan struct{})
		p := &Process{backoffCancel: cancel}

		p.mutex.Lock()
		p.cancelBackoffLocked()
		p.mutex.Unlock()

		if p.backoffCancel != nil {
			t.Errorf("backoffCancel = %#v; want nil", p.backoffCancel)
		}
		select {
		case <-cancel:
		default:
			t.Error("cancellation channel was not closed")
		}
	})

	t.Run("appele deux fois : pas de panic", func(t *testing.T) {
		p := &Process{backoffCancel: make(chan struct{})}

		p.mutex.Lock()
		p.cancelBackoffLocked()
		p.cancelBackoffLocked()
		p.mutex.Unlock()
	})
}

// ============================ backoff (goroutine) ============================

// backoff ne doit rien relancer si son tour est passe ou annule.
func TestBackoffDoesNotStartWhenStale(t *testing.T) {
	cfg := config.ProgramConfig{Cmd: "sleep 5", Umask: -1}

	t.Run("canal different du canal courant", func(t *testing.T) {
		current := make(chan struct{})
		stale := make(chan struct{})
		p := &Process{Name: "test", state: Backoff, backoffCancel: current, Cfg: cfg}

		p.backoff(stale, 10*time.Millisecond)

		p.mutex.Lock()
		defer p.mutex.Unlock()
		if p.state != Backoff || p.cmd != nil {
			t.Errorf("state = %v, cmd = %v; want %v and no command", p.state, p.cmd, Backoff)
		}
	})

	t.Run("etat different de BACKOFF", func(t *testing.T) {
		cancel := make(chan struct{})
		p := &Process{Name: "test", state: Stopped, backoffCancel: cancel, Cfg: cfg}

		p.backoff(cancel, 10*time.Millisecond)

		p.mutex.Lock()
		defer p.mutex.Unlock()
		if p.state != Stopped || p.cmd != nil {
			t.Errorf("state = %v, cmd = %v; want %v and no command", p.state, p.cmd, Stopped)
		}
	})

	t.Run("annule avant la fin du delai", func(t *testing.T) {
		cancel := make(chan struct{})
		p := &Process{Name: "test", state: Backoff, backoffCancel: cancel, Cfg: cfg}
		close(cancel)

		done := make(chan struct{})
		go func() {
			p.backoff(cancel, time.Hour)
			close(done)
		}()

		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("backoff() did not return after cancellation")
		}

		p.mutex.Lock()
		defer p.mutex.Unlock()
		if p.cmd != nil {
			t.Errorf("cmd = %v; want no command started", p.cmd)
		}
	})
}

// ============================ startretries : scenarios complets ============================

// false, startretries=3 : 1 lancement initial + 3 retries = 4, puis FATAL.
func TestStartRetries_FatalAfterRetries(t *testing.T) {
	f := retryLaunchFile(t)
	p := retryProcess(t, config.ProgramConfig{
		Cmd:          retryExitCmd(f, "1"),
		StartSecs:    1,
		StartRetries: 3,
	})

	if err := p.Start(); err != nil {
		t.Fatalf("Start() returned an unexpected error: %v", err)
	}
	retryWaitState(t, p, Fatal, 5*time.Second)

	if got := retryLaunches(t, f); got != 4 {
		t.Errorf("launches = %d; want 4", got)
	}
	if got := retryCount(p); got != 4 {
		t.Errorf("startRetryCount = %d; want 4", got)
	}
}

// startretries=0 : un seul essai, puis FATAL directement.
func TestStartRetries_ZeroRetries(t *testing.T) {
	f := retryLaunchFile(t)
	p := retryProcess(t, config.ProgramConfig{
		Cmd:          retryExitCmd(f, "1"),
		StartSecs:    1,
		StartRetries: 0,
	})

	_ = p.Start()
	retryWaitState(t, p, Fatal, 3*time.Second)

	time.Sleep(300 * time.Millisecond) // verifie qu'aucun relancement n'arrive ensuite
	if got := retryLaunches(t, f); got != 1 {
		t.Errorf("launches = %d; want 1", got)
	}
}

// exit 0 avant startsecs reste un echec de demarrage.
func TestStartRetries_ExitZeroBeforeStartSecsIsFailure(t *testing.T) {
	f := retryLaunchFile(t)
	p := retryProcess(t, config.ProgramConfig{
		Cmd:          retryExitCmd(f, "0"),
		StartSecs:    1,
		StartRetries: 2,
	})

	_ = p.Start()
	retryWaitState(t, p, Fatal, 5*time.Second)

	if got := retryLaunches(t, f); got != 3 {
		t.Errorf("launches = %d; want 3", got)
	}
}

// On doit passer par BACKOFF entre deux tentatives, et jamais par RUNNING.
func TestStartRetries_PassesThroughBackoff(t *testing.T) {
	p := retryProcess(t, config.ProgramConfig{
		Cmd:          "false",
		StartSecs:    1,
		StartRetries: 2,
	})

	_ = p.Start()
	seen := retryObserve(t, p, Fatal, 5*time.Second)

	if !slices.Contains(seen, Backoff) {
		t.Errorf("states seen = %v; want it to include %v", seen, Backoff)
	}
	if slices.Contains(seen, Running) {
		t.Errorf("states seen = %v; a process failing at start must never be %v", seen, Running)
	}
	if last := seen[len(seen)-1]; last != Fatal {
		t.Errorf("last state = %v; want %v", last, Fatal)
	}
}

// Programme introuvable : l'echec est signale par Start, puis FATAL apres les retries.
func TestStartRetries_BinaryNotFound(t *testing.T) {
	p := retryProcess(t, config.ProgramConfig{
		Cmd:          "/chemin/qui/nexiste/pas",
		StartSecs:    1,
		StartRetries: 2,
	})

	if err := p.Start(); err == nil {
		t.Error("Start() returned no error for a missing executable")
	}
	retryWaitState(t, p, Fatal, 5*time.Second)

	// 1 echec synchrone (dans Start) + 2 retries en arriere-plan.
	if got := retryCount(p); got != 3 {
		t.Errorf("startRetryCount = %d; want 3", got)
	}
}

// Un process qui tient startsecs passe RUNNING et remet le compteur a 0.
func TestStartRetries_CounterResetOnRunning(t *testing.T) {
	p := retryProcess(t, config.ProgramConfig{
		Cmd:          "sleep 3",
		StartSecs:    1,
		StartRetries: 3,
	})

	_ = p.Start()
	retryWaitState(t, p, Running, 3*time.Second)

	if got := retryCount(p); got != 0 {
		t.Errorf("startRetryCount = %d; want 0", got)
	}
}

// Echoue 2 fois, puis tient : RUNNING et compteur a 0.
func TestStartRetries_FailsThenStabilizes(t *testing.T) {
	f := retryLaunchFile(t)
	script := "echo x >> " + f + "; n=$(wc -l < " + f + "); if [ \"$n\" -le 2 ]; then exit 1; fi; sleep 4"
	p := retryProcess(t, config.ProgramConfig{
		Cmd:          "sh -c '" + script + "'",
		StartSecs:    1,
		StartRetries: 3,
	})

	_ = p.Start()
	retryWaitState(t, p, Running, 6*time.Second)

	if got := retryLaunches(t, f); got != 3 {
		t.Errorf("launches = %d; want 3", got)
	}
	if got := retryCount(p); got != 0 {
		t.Errorf("startRetryCount = %d; want 0", got)
	}
}

// Start depuis FATAL : de nouveaux retries doivent avoir lieu
// (echoue tant que Start() ne remet pas startRetryCount a 0).
func TestStartRetries_StartFromFatal(t *testing.T) {
	f := retryLaunchFile(t)
	p := retryProcess(t, config.ProgramConfig{
		Cmd:          retryExitCmd(f, "1"),
		StartSecs:    1,
		StartRetries: 2,
	})

	_ = p.Start()
	retryWaitState(t, p, Fatal, 5*time.Second)
	if got := retryLaunches(t, f); got != 3 {
		t.Fatalf("1st cycle: launches = %d; want 3", got)
	}

	_ = p.Start()
	retryWaitState(t, p, Fatal, 5*time.Second)
	if got := retryLaunches(t, f); got != 6 {
		t.Errorf("2nd cycle: launches = %d; want 6", got)
	}
}

// Start pendant BACKOFF ne doit pas creer de doublon.
func TestStartRetries_StartIgnoredWhileBackoff(t *testing.T) {
	f := retryLaunchFile(t)
	p := retryProcess(t, config.ProgramConfig{
		Cmd:          retryExitCmd(f, "1"),
		StartSecs:    1,
		StartRetries: 1,
	})

	_ = p.Start()
	retryWaitState(t, p, Backoff, 2*time.Second)

	if err := p.Start(); !errors.Is(err, ErrAlreadyRunning) {
		t.Errorf("Start() during backoff error = %v; want %v", err, ErrAlreadyRunning)
	}
	retryWaitState(t, p, Fatal, 3*time.Second)

	if got := retryLaunches(t, f); got != 2 {
		t.Errorf("launches = %d; want 2", got)
	}
}

// Stop pendant BACKOFF annule le prochain essai : plus aucun lancement ensuite.
func TestStartRetries_StopDuringBackoff(t *testing.T) {
	f := retryLaunchFile(t)
	p := retryProcess(t, config.ProgramConfig{
		Cmd:          retryExitCmd(f, "1"),
		StartSecs:    1,
		StartRetries: 5,
	})

	_ = p.Start()
	retryWaitState(t, p, Backoff, 2*time.Second)

	if err := p.Stop(); err != nil {
		t.Fatalf("Stop() returned an unexpected error: %v", err)
	}
	if got := retryState(p); got != Stopped {
		t.Errorf("state = %v; want %v", got, Stopped)
	}

	p.mutex.Lock()
	cancel := p.backoffCancel
	p.mutex.Unlock()
	if cancel != nil {
		t.Errorf("backoffCancel = %#v; want nil", cancel)
	}

	time.Sleep(500 * time.Millisecond) // plus long que les delais de backoff suivants
	if got := retryLaunches(t, f); got != 1 {
		t.Errorf("launches = %d; want 1 (no retry after Stop)", got)
	}
	if got := retryState(p); got != Stopped {
		t.Errorf("state = %v after waiting; want %v", got, Stopped)
	}
}