package manager

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"taskmaster/config" // adapte le chemin au nom de ton module (go.mod)
)

func init() {
	// Backoff très court pendant les tests
	backoffDelay = func(retry int) time.Duration {
		return time.Duration(retry) * 50 * time.Millisecond
	}
}

// ---------- helpers ----------

func newTestProcess(t *testing.T, cfg config.ProgramConfig) *Process {
	t.Helper()
	cfg.AutoRestart = "never" // on isole les retries de autorestart
	procs, err := newProcesses("test", cfg)
	if err != nil {
		t.Fatalf("newProcesses: %v", err)
	}
	return procs[0]
}

func getState(p *Process) State {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	return p.state
}

func getRetryCount(p *Process) int {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	return p.startRetryCount
}

func waitState(t *testing.T, p *Process, want State, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if getState(p) == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timeout: état attendu %v, état actuel %v", want, getState(p))
}

// nombre de lignes écrites dans le fichier = nombre de lancements réels
func countLaunches(t *testing.T, file string) int {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		if os.IsNotExist(err) {
			return 0
		}
		t.Fatalf("read %s: %v", file, err)
	}
	return len(strings.Split(strings.TrimSpace(string(data)), "\n"))
}

func launchFile(t *testing.T) string {
	return filepath.Join(t.TempDir(), "launches.txt")
}

// ---------- tests ----------

// false, startretries=3 : 1 lancement initial + 3 retries = 4, puis FATAL
func TestStartRetries_FatalAfterRetries(t *testing.T) {
	f := launchFile(t)
	p := newTestProcess(t, config.ProgramConfig{
		Cmd:          "sh -c 'echo x >> " + f + "; exit 1'", // adapte le nom du champ
		StartSecs:    1,
		StartRetries: 3,
	})

	if err := p.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitState(t, p, Fatal, 5*time.Second)

	if got := countLaunches(t, f); got != 4 {
		t.Errorf("lancements = %d, attendu 4", got)
	}
	if got := getRetryCount(p); got != 4 {
		t.Errorf("startRetryCount = %d, attendu 4", got)
	}
}

// startretries=0 : un seul essai, puis FATAL directement
func TestStartRetries_ZeroRetries(t *testing.T) {
	f := launchFile(t)
	p := newTestProcess(t, config.ProgramConfig{
		Cmd:          "sh -c 'echo x >> " + f + "; exit 1'",
		StartSecs:    1,
		StartRetries: 0,
	})

	_ = p.Start()
	waitState(t, p, Fatal, 3*time.Second)

	time.Sleep(300 * time.Millisecond) // vérifie qu'aucun relancement n'arrive après
	if got := countLaunches(t, f); got != 1 {
		t.Errorf("lancements = %d, attendu 1", got)
	}
}

// exit 0 avant starttime reste un échec de démarrage
func TestStartRetries_ExitZeroBeforeStartTimeIsFailure(t *testing.T) {
	f := launchFile(t)
	p := newTestProcess(t, config.ProgramConfig{
		Cmd:          "sh -c 'echo x >> " + f + "; exit 0'",
		StartSecs:    1,
		StartRetries: 2,
	})

	_ = p.Start()
	waitState(t, p, Fatal, 5*time.Second)

	if got := countLaunches(t, f); got != 3 {
		t.Errorf("lancements = %d, attendu 3", got)
	}
}

// on doit passer par BACKOFF entre deux tentatives
func TestStartRetries_PassesThroughBackoff(t *testing.T) {
	backoffDelay = func(retry int) time.Duration { return 500 * time.Millisecond }
	defer func() {
		backoffDelay = func(retry int) time.Duration {
			return time.Duration(retry) * 50 * time.Millisecond
		}
	}()

	p := newTestProcess(t, config.ProgramConfig{
		Cmd:          "false",
		StartSecs:    1,
		StartRetries: 1,
	})

	_ = p.Start()
	waitState(t, p, Backoff, 2*time.Second)
	waitState(t, p, Fatal, 3*time.Second)
}

// programme introuvable : FATAL après les retries, et Start renvoie une erreur
func TestStartRetries_BinaryNotFound(t *testing.T) {
	p := newTestProcess(t, config.ProgramConfig{
		Cmd:          "/chemin/qui/nexiste/pas",
		StartSecs:    1,
		StartRetries: 2,
	})

	if err := p.Start(); err == nil {
		t.Error("Start aurait dû renvoyer une erreur")
	}
	waitState(t, p, Fatal, 5*time.Second)
}

// un process qui tient starttime passe RUNNING et remet le compteur à 0
func TestStartRetries_CounterResetOnRunning(t *testing.T) {
	p := newTestProcess(t, config.ProgramConfig{
		Cmd:          "sleep 3",
		StartSecs:    1,
		StartRetries: 3,
	})

	_ = p.Start()
	waitState(t, p, Running, 3*time.Second)

	if got := getRetryCount(p); got != 0 {
		t.Errorf("startRetryCount = %d, attendu 0", got)
	}
}

// échoue 2 fois, puis tient : RUNNING et compteur à 0
func TestStartRetries_FailsThenStabilizes(t *testing.T) {
	f := launchFile(t)
	script := "echo x >> " + f + "; n=$(wc -l < " + f + "); if [ \"$n\" -le 2 ]; then exit 1; fi; sleep 4"
	p := newTestProcess(t, config.ProgramConfig{
		Cmd:          "sh -c '" + script + "'",
		StartSecs:    1,
		StartRetries: 3,
	})

	_ = p.Start()
	waitState(t, p, Running, 6*time.Second)

	if got := countLaunches(t, f); got != 3 {
		t.Errorf("lancements = %d, attendu 3", got)
	}
	if got := getRetryCount(p); got != 0 {
		t.Errorf("startRetryCount = %d, attendu 0", got)
	}
}

// start depuis FATAL : de nouveaux retries doivent avoir lieu
// (échoue tant que Start() ne remet pas startRetryCount à 0)
func TestStartRetries_StartFromFatal(t *testing.T) {
	f := launchFile(t)
	p := newTestProcess(t, config.ProgramConfig{
		Cmd:          "sh -c 'echo x >> " + f + "; exit 1'",
		StartSecs:    1,
		StartRetries: 2,
	})

	_ = p.Start()
	waitState(t, p, Fatal, 5*time.Second)
	if got := countLaunches(t, f); got != 3 {
		t.Fatalf("1er cycle : lancements = %d, attendu 3", got)
	}

	_ = p.Start()
	waitState(t, p, Fatal, 5*time.Second)
	if got := countLaunches(t, f); got != 6 {
		t.Errorf("2e cycle : lancements = %d, attendu 6", got)
	}
}

// Start pendant STARTING / BACKOFF ne doit pas créer de doublon
func TestStart_IgnoredWhileBackoff(t *testing.T) {
	backoffDelay = func(retry int) time.Duration { return 500 * time.Millisecond }
	defer func() {
		backoffDelay = func(retry int) time.Duration {
			return time.Duration(retry) * 50 * time.Millisecond
		}
	}()

	f := launchFile(t)
	p := newTestProcess(t, config.ProgramConfig{
		Cmd:          "sh -c 'echo x >> " + f + "; exit 1'",
		StartSecs:    1,
		StartRetries: 1,
	})

	_ = p.Start()
	waitState(t, p, Backoff, 2*time.Second)
	_ = p.Start() // doit être ignoré
	waitState(t, p, Fatal, 3*time.Second)

	if got := countLaunches(t, f); got != 2 {
		t.Errorf("lancements = %d, attendu 2", got)
	}
}