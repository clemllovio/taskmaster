package manager

import (
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"taskmaster/config"
	"taskmaster/logger"
)

// ============================ Helpers (reload) ============================

// rlConfig : un "sleep 30" lancé au démarrage, RUNNING tout de suite (startsecs = 0).
func rlConfig(name string, numprocs int) config.ProgramConfig {
	return config.ProgramConfig{
		Name:         name,
		Cmd:          "sleep 30",
		NumProcs:     numprocs,
		Umask:        -1,
		AutoStart:    true,
		AutoRestart:  config.RestartNever,
		ExitCodes:    []int{0},
		StartSecs:    0,
		StartRetries: 0,
		StopSignal:   config.SigTerm,
		StopWaitSecs: 2,
	}
}

// rlManager crée un manager, lance l'autostart, et attend que tout soit RUNNING.
// Le Cleanup garantit qu'aucun processus ne survit au test.
func rlManager(t *testing.T, cfgs ...config.ProgramConfig) Manager {
	t.Helper()
	mgr, err := New(cfgs, logger.New(io.Discard, logger.Debug))
	if err != nil {
		t.Fatalf("New() : erreur inattendue : %v", err)
	}
	t.Cleanup(func() { _ = mgr.Shutdown() })
	if err := mgr.AutoStart(); err != nil {
		t.Fatalf("AutoStart() : erreur inattendue : %v", err)
	}
	for _, cfg := range cfgs {
		if cfg.AutoStart {
			for _, name := range rlNames(cfg) {
				rlWaitState(t, mgr, name, Running)
			}
		}
	}
	return mgr
}

// rlNames renvoie les noms de processus attendus pour une config.
func rlNames(cfg config.ProgramConfig) []string {
	n := max(cfg.NumProcs, 1)
	names := make([]string, n)
	for i := range n {
		names[i] = processName(cfg.Name, i, n)
	}
	return names
}

// rlStatus renvoie le statut d'un processus, et false s'il n'existe pas.
func rlStatus(mgr Manager, name string) (ProcessStatus, bool) {
	for _, s := range mgr.Status() {
		if s.Name == name {
			return s, true
		}
	}
	return ProcessStatus{}, false
}

// rlStatusNames renvoie tous les noms affichés par Status, dans l'ordre.
func rlStatusNames(mgr Manager) []string {
	var names []string
	for _, s := range mgr.Status() {
		names = append(names, s.Name)
	}
	return names
}

func rlWaitState(t *testing.T, mgr Manager, name string, want State) ProcessStatus {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		s, ok := rlStatus(mgr, name)
		if ok && s.State == want {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("processus %q : état = %v (existe : %v), attendu %v", name, s.State, ok, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func rlPID(t *testing.T, mgr Manager, name string) int {
	t.Helper()
	s, ok := rlStatus(mgr, name)
	if !ok {
		t.Fatalf("processus %q absent de Status()", name)
	}
	if s.PID == 0 {
		t.Fatalf("processus %q : PID = 0 (il ne tourne pas ?)", name)
	}
	return s.PID
}

// rlAlive dit si un PID correspond encore à un processus vivant du système.
func rlAlive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

// rlExpectDead attend un peu que le processus disparaisse du système.
func rlExpectDead(t *testing.T, pid int, what string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for rlAlive(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("%s (PID %d) tourne encore : orphelin après le reload", what, pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// ============================ Unchanged ============================

// Le test le plus important en soutenance : un programme non modifié ne redémarre PAS.
func TestReload_UnchangedKeepsRunning(t *testing.T) {
	web, db := rlConfig("web", 1), rlConfig("db", 1)
	mgr := rlManager(t, web, db)
	pidWeb, pidDB := rlPID(t, mgr, "web"), rlPID(t, mgr, "db")

	if err := mgr.Reload([]config.ProgramConfig{web, db}); err != nil {
		t.Fatalf("Reload() = %v, attendu nil", err)
	}

	if got := rlPID(t, mgr, "web"); got != pidWeb {
		t.Errorf("web : PID %d -> %d, alors que sa config n'a pas changé (il a été redémarré)", pidWeb, got)
	}
	if got := rlPID(t, mgr, "db"); got != pidDB {
		t.Errorf("db : PID %d -> %d, alors que sa config n'a pas changé (il a été redémarré)", pidDB, got)
	}
}

// Même config, mais donnée dans un autre ordre : rien ne doit bouger.
func TestReload_OrderDoesNotMatter(t *testing.T) {
	a, b := rlConfig("a", 1), rlConfig("b", 1)
	mgr := rlManager(t, a, b)
	pidA, pidB := rlPID(t, mgr, "a"), rlPID(t, mgr, "b")

	if err := mgr.Reload([]config.ProgramConfig{b, a}); err != nil {
		t.Fatalf("Reload() = %v, attendu nil", err)
	}
	if rlPID(t, mgr, "a") != pidA || rlPID(t, mgr, "b") != pidB {
		t.Error("changer l'ordre des programmes dans la config a redémarré des processus")
	}
}

// ============================ Added ============================

func TestReload_AddedAutostartIsStarted(t *testing.T) {
	web := rlConfig("web", 1)
	mgr := rlManager(t, web)

	if err := mgr.Reload([]config.ProgramConfig{web, rlConfig("api", 1)}); err != nil {
		t.Fatalf("Reload() = %v, attendu nil", err)
	}
	rlWaitState(t, mgr, "api", Running)
}

func TestReload_AddedWithoutAutostartStaysStopped(t *testing.T) {
	web := rlConfig("web", 1)
	mgr := rlManager(t, web)

	api := rlConfig("api", 1)
	api.AutoStart = false
	if err := mgr.Reload([]config.ProgramConfig{web, api}); err != nil {
		t.Fatalf("Reload() = %v, attendu nil", err)
	}

	s, ok := rlStatus(mgr, "api")
	if !ok {
		t.Fatal("api absent de Status() après le reload")
	}
	if s.State != Stopped {
		t.Errorf("api : état = %v, attendu %v (autostart: false)", s.State, Stopped)
	}
}

// Un programme ajouté doit être pilotable par les commandes du shell.
func TestReload_AddedIsControllable(t *testing.T) {
	web := rlConfig("web", 1)
	mgr := rlManager(t, web)

	api := rlConfig("api", 2)
	api.AutoStart = false
	if err := mgr.Reload([]config.ProgramConfig{web, api}); err != nil {
		t.Fatalf("Reload() = %v, attendu nil", err)
	}

	second := rlNames(api)[1]
	if err := mgr.Start([]string{second}); err != nil {
		t.Fatalf("Start(%q) = %v : le processus n'est pas dans la map processes ?", second, err)
	}
	rlWaitState(t, mgr, second, Running)

	if err := mgr.Start([]string{"api:*"}); err != nil {
		t.Fatalf(`Start("api:*") = %v : le programme n'est pas dans la map programs ?`, err)
	}
	for _, name := range rlNames(api) {
		rlWaitState(t, mgr, name, Running)
	}
}

// ============================ Removed ============================

func TestReload_RemovedIsStoppedAndForgotten(t *testing.T) {
	web, old := rlConfig("web", 1), rlConfig("old", 2)
	mgr := rlManager(t, web, old)
	pids := []int{rlPID(t, mgr, rlNames(old)[0]), rlPID(t, mgr, rlNames(old)[1])}

	if err := mgr.Reload([]config.ProgramConfig{web}); err != nil {
		t.Fatalf("Reload() = %v, attendu nil", err)
	}

	if got := rlStatusNames(mgr); !slices.Equal(got, []string{"web"}) {
		t.Errorf("Status() après reload = %q, attendu [web]", got)
	}
	for _, pid := range pids {
		rlExpectDead(t, pid, "un processus du programme retiré")
	}
}

// Un programme retiré ne doit plus être joignable, ni par son nom, ni par prog:*.
func TestReload_RemovedNotReachable(t *testing.T) {
	web, old := rlConfig("web", 1), rlConfig("old", 1)
	mgr := rlManager(t, web, old)

	if err := mgr.Reload([]config.ProgramConfig{web}); err != nil {
		t.Fatalf("Reload() = %v, attendu nil", err)
	}

	if err := mgr.Start([]string{"old"}); !errors.Is(err, ErrNoSuchProcess) {
		t.Errorf(`Start("old") = %v, attendu ErrNoSuchProcess (encore dans la map processes ?)`, err)
	}
	if err := mgr.Start([]string{"old:*"}); !errors.Is(err, ErrNoSuchProgram) {
		t.Errorf(`Start("old:*") = %v, attendu ErrNoSuchProgram (encore dans la map programs ?)`, err)
	}
	if slices.Contains(mgr.Programs(), "old") {
		t.Errorf("Programs() = %q, contient encore old", mgr.Programs())
	}
}

// Retirer un programme qui ne tournait pas n'est pas une erreur.
func TestReload_RemovedNotRunningIsNotAnError(t *testing.T) {
	web := rlConfig("web", 1)
	idle := rlConfig("idle", 1)
	idle.AutoStart = false
	mgr := rlManager(t, web, idle)

	if err := mgr.Reload([]config.ProgramConfig{web}); err != nil {
		t.Errorf("Reload() = %v, attendu nil (idle ne tournait pas, ce n'est pas une erreur)", err)
	}
}

// Retirer un programme ne doit pas toucher aux processus des autres.
func TestReload_RemovedDoesNotTouchOthers(t *testing.T) {
	web, old := rlConfig("web", 2), rlConfig("old", 1)
	mgr := rlManager(t, web, old)

	if err := mgr.Reload([]config.ProgramConfig{web}); err != nil {
		t.Fatalf("Reload() = %v, attendu nil", err)
	}
	for _, name := range rlNames(web) {
		if err := mgr.Stop([]string{name}); err != nil {
			t.Errorf("Stop(%q) = %v : le processus a disparu de la map processes ?", name, err)
		}
	}
}

// ============================ Changed ============================

func TestReload_ChangedIsRestartedWithNewConfig(t *testing.T) {
	web := rlConfig("web", 1)
	mgr := rlManager(t, web)
	oldPID := rlPID(t, mgr, "web")

	changed := web
	changed.Cmd = "sleep 31"
	if err := mgr.Reload([]config.ProgramConfig{changed}); err != nil {
		t.Fatalf("Reload() = %v, attendu nil", err)
	}

	rlExpectDead(t, oldPID, "l'ancienne version de web")
	s := rlWaitState(t, mgr, "web", Running)
	if s.PID == oldPID {
		t.Errorf("web : même PID %d après un changement de config (pas redémarré)", oldPID)
	}
}

// Un programme modifié avec autostart: false est arrêté, et reste arrêté.
func TestReload_ChangedWithoutAutostart(t *testing.T) {
	web := rlConfig("web", 1)
	mgr := rlManager(t, web)
	oldPID := rlPID(t, mgr, "web")

	changed := web
	changed.AutoStart = false
	if err := mgr.Reload([]config.ProgramConfig{changed}); err != nil {
		t.Fatalf("Reload() = %v, attendu nil", err)
	}

	rlExpectDead(t, oldPID, "l'ancienne version de web")
	s, ok := rlStatus(mgr, "web")
	if !ok || s.State != Stopped {
		t.Errorf("web : état = %v (existe : %v), attendu %v", s.State, ok, Stopped)
	}
}

// numprocs change : les noms changent, les deux maps doivent suivre.
func TestReload_ChangedNumProcs(t *testing.T) {
	web := rlConfig("web", 1)
	mgr := rlManager(t, web)
	oldPID := rlPID(t, mgr, "web")

	changed := rlConfig("web", 3)
	if err := mgr.Reload([]config.ProgramConfig{changed}); err != nil {
		t.Fatalf("Reload() = %v, attendu nil", err)
	}

	rlExpectDead(t, oldPID, "l'ancien web")
	want := rlNames(changed)
	if got := rlStatusNames(mgr); !slices.Equal(got, want) {
		t.Errorf("Status() = %q, attendu %q", got, want)
	}
	for _, name := range want {
		rlWaitState(t, mgr, name, Running)
	}
	// L'ancien nom ne doit plus exister dans la map processes.
	if want[0] != "web" {
		if err := mgr.Stop([]string{"web"}); !errors.Is(err, ErrNoSuchProcess) {
			t.Errorf(`Stop("web") = %v, attendu ErrNoSuchProcess (ancien nom resté dans la map ?)`, err)
		}
	}

	// Et dans l'autre sens : 3 -> 1.
	back := rlConfig("web", 1)
	if err := mgr.Reload([]config.ProgramConfig{back}); err != nil {
		t.Fatalf("Reload() retour à 1 = %v, attendu nil", err)
	}
	if got := rlStatusNames(mgr); !slices.Equal(got, []string{"web"}) {
		t.Errorf("Status() après retour à 1 = %q, attendu [web]", got)
	}
	for _, name := range want {
		if name == "web" {
			continue
		}
		if err := mgr.Start([]string{name}); !errors.Is(err, ErrNoSuchProcess) {
			t.Errorf("Start(%q) = %v, attendu ErrNoSuchProcess (ancien processus resté dans la map ?)", name, err)
		}
	}
}

// ============================ Tout en même temps ============================

func TestReload_Mixed(t *testing.T) {
	keep, change, remove := rlConfig("keep", 1), rlConfig("change", 1), rlConfig("remove", 1)
	mgr := rlManager(t, keep, change, remove)
	pidKeep := rlPID(t, mgr, "keep")
	pidChange := rlPID(t, mgr, "change")
	pidRemove := rlPID(t, mgr, "remove")

	changed := change
	changed.StopWaitSecs = 3
	added := rlConfig("added", 1)
	if err := mgr.Reload([]config.ProgramConfig{keep, changed, added}); err != nil {
		t.Fatalf("Reload() = %v, attendu nil", err)
	}

	if got, want := rlStatusNames(mgr), []string{"added", "change", "keep"}; !slices.Equal(got, want) {
		t.Errorf("Status() = %q, attendu %q", got, want)
	}
	if rlPID(t, mgr, "keep") != pidKeep {
		t.Error("keep a été redémarré alors qu'il n'a pas changé")
	}
	rlExpectDead(t, pidChange, "l'ancienne version de change")
	rlExpectDead(t, pidRemove, "remove")
	rlWaitState(t, mgr, "change", Running)
	rlWaitState(t, mgr, "added", Running)
}

// Deux reloads de suite avec la même config : le deuxième ne fait rien.
func TestReload_Idempotent(t *testing.T) {
	web := rlConfig("web", 1)
	mgr := rlManager(t, web)

	changed := web
	changed.Cmd = "sleep 32"
	if err := mgr.Reload([]config.ProgramConfig{changed}); err != nil {
		t.Fatalf("1er Reload() = %v", err)
	}
	pid := rlWaitState(t, mgr, "web", Running).PID

	if err := mgr.Reload([]config.ProgramConfig{changed}); err != nil {
		t.Fatalf("2e Reload() = %v", err)
	}
	if got := rlPID(t, mgr, "web"); got != pid {
		t.Errorf("2e reload identique : PID %d -> %d (redémarré pour rien)", pid, got)
	}
}

// Une config vide retire tout.
func TestReload_ToEmpty(t *testing.T) {
	mgr := rlManager(t, rlConfig("a", 1), rlConfig("b", 2))
	if err := mgr.Reload(nil); err != nil {
		t.Fatalf("Reload(nil) = %v, attendu nil", err)
	}
	if got := mgr.Status(); len(got) != 0 {
		t.Errorf("Status() = %v, attendu vide", got)
	}
}

// ============================ Arrêt et concurrence ============================

func TestReload_WhileShuttingDown(t *testing.T) {
	web := rlConfig("web", 1)
	mgr := rlManager(t, web)
	if err := mgr.Shutdown(); err != nil {
		t.Fatalf("Shutdown() = %v", err)
	}

	err := mgr.Reload([]config.ProgramConfig{web, rlConfig("api", 1)})
	if err == nil {
		t.Fatal("Reload() après Shutdown = nil, attendu une erreur")
	}
	if _, ok := rlStatus(mgr, "api"); ok {
		t.Error("api a été ajouté alors que taskmaster s'arrête")
	}
}

// Status doit rester disponible pendant qu'un reload attend l'arrêt d'un programme lent.
func TestReload_StatusNotBlockedDuringStop(t *testing.T) {
	slow := rlConfig("slow", 1)
	slow.Cmd = `sh -c 'trap "" TERM; while :; do sleep 0.1; done'`
	slow.StopWaitSecs = 2
	mgr := rlManager(t, slow)
	time.Sleep(300 * time.Millisecond) // laisse au shell le temps d'installer son trap

	done := make(chan error, 1)
	go func() { done <- mgr.Reload(nil) }() // retire slow : ~2 s d'attente avant le SIGKILL

	time.Sleep(300 * time.Millisecond)
	got := make(chan struct{})
	go func() { mgr.Status(); close(got) }()
	select {
	case <-got:
	case <-time.After(500 * time.Millisecond):
		t.Error("Status() bloqué pendant le reload : le verrou est gardé pendant les Stop()")
	}

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Reload() ne s'est pas terminé")
	}
	if _, ok := rlStatus(mgr, "slow"); ok {
		t.Error("slow est toujours dans Status() après le reload")
	}
}

// Des commandes et des reloads en même temps : à lancer avec -race.
func TestReload_Concurrent(t *testing.T) {
	a, b := rlConfig("a", 2), rlConfig("b", 1)
	mgr := rlManager(t, a, b)
	c := rlConfig("c", 1)

	var wg sync.WaitGroup
	for i := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if i%2 == 0 {
				_ = mgr.Reload([]config.ProgramConfig{a, b, c})
			} else {
				_ = mgr.Reload([]config.ProgramConfig{a, b})
			}
		}()
	}
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				mgr.Status()
				_ = mgr.Start([]string{"all"})
				mgr.Programs()
			}
		}()
	}
	wg.Wait()

	// Quel que soit l'ordre, a et b sont toujours là et cohérents.
	names := strings.Join(rlStatusNames(mgr), " ")
	for _, name := range append(rlNames(a), rlNames(b)...) {
		if !strings.Contains(names, name) {
			t.Errorf("%q a disparu après des reloads concurrents (Status = %s)", name, names)
		}
	}
}