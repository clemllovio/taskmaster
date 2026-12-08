package manager

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"sync"

	"taskmaster/config"
)

// ============================ Helpers ============================

func cfgFor(command string) config.ProgramConfig {
	return config.ProgramConfig{Cmd: command}
}

func stopCmd(cmd *exec.Cmd) {
	cmd.Process.Kill()
	cmd.Wait()
}

// runToEnd lance la config, attend la fin du process et renvoie son code de sortie.
func runToEnd(t *testing.T, cfg config.ProgramConfig) int {
	t.Helper()
	cmd, err := launchCmd(cfg)
	if err != nil {
		t.Fatalf("launchCmd : %v", err)
	}
	code, err := waitCmd(cmd)
	if err != nil {
		t.Fatalf("waitCmd : %v", err)
	}
	return code
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("lecture de %s : %v", path, err)
	}
	return string(b)
}

func newTestProcess(command string) *Process {
	cfg := cfgFor(command)
	cfg.Umask = -1 // non défini : on ne touche pas au umask du process de test
	return &Process{Name: "test_0", state: Stopped, Cfg: cfg}
}

func waitForState(t *testing.T, p *Process, want State, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if p.Status().State == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("état %s non atteint après %v (actuel : %s)", want, timeout, p.Status().State)
}

func getExitCode(p *Process) int {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	return p.exitCode
}

func waitDone(t *testing.T, p *Process, timeout time.Duration) {
	t.Helper()
	p.mutex.Lock()
	done := p.done
	p.mutex.Unlock()

	if done == nil {
		t.Fatal("done est nil : Start() n'a pas réussi ?")
	}
	select {
	case <-done:
	case <-time.After(timeout):
		t.Fatalf("process non terminé après %v", timeout)
	}
}

// ============================ splitCmd ============================

func TestSplitCmd(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantProg string
		wantArgs []string
		wantErr  bool
	}{
		{"programme et un argument", "sleep 2", "sleep", []string{"2"}, false},
		{"espaces multiples", "  ls   -la ", "ls", []string{"-la"}, false},
		{"programme seul", "true", "true", nil, false},
		{"plusieurs arguments", "echo a b c", "echo", []string{"a", "b", "c"}, false},
		{"tabulation", "echo\ta", "echo", []string{"a"}, false},
		{"chaîne vide", "", "", nil, true},
		{"que des espaces", "   ", "", nil, true},
		{"guillemets doubles", `sh -c "exit 3"`, "sh", []string{"-c", "exit 3"}, false},
		{"apostrophes", `echo 'a b'`, "echo", []string{"a b"}, false},
		{"collage", `echo a"b c"d`, "echo", []string{"ab cd"}, false},
		{"mot vide", `echo ""`, "echo", []string{""}, false},
		{"apostrophe dans guillemets", `echo "it's"`, "echo", []string{"it's"}, false},
		{"guillemet dans apostrophes", `echo '"'`, "echo", []string{`"`}, false},
		{"échappement hors guillemets", `echo a\ b`, "echo", []string{"a b"}, false},
		{"échappement dans guillemets", `echo "a\"b"`, "echo", []string{`a"b`}, false},
		{"antislash littéral dans apostrophes", `echo 'a\b'`, "echo", []string{`a\b`}, false},
		{"accents", `echo "été"`, "echo", []string{"été"}, false},
		{"guillemet non fermé", `echo "abc`, "", nil, true},
		{"apostrophe non fermée", `echo 'abc`, "", nil, true},
		{"antislash final", `echo abc\`, "", nil, true},
		{"que des guillemets vides", `""`, "", nil, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			prog, args, err := splitCmd(tc.input)

			if (err != nil) != tc.wantErr {
				t.Fatalf("erreur = %v, erreur attendue = %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			if prog != tc.wantProg {
				t.Errorf("programme = %q, attendu %q", prog, tc.wantProg)
			}
			if !slices.Equal(args, tc.wantArgs) {
				t.Errorf("arguments = %q, attendus %q", args, tc.wantArgs)
			}
		})
	}
}

// ============================ launchCmd : base ============================

func TestLaunchCmd_Valid(t *testing.T) {
	cmd, err := launchCmd(cfgFor("sleep 2"))
	if err != nil {
		t.Fatalf("erreur inattendue : %v", err)
	}
	defer stopCmd(cmd)

	if cmd.Process.Pid <= 0 {
		t.Errorf("PID invalide : %d", cmd.Process.Pid)
	}
	if err := cmd.Process.Signal(syscall.Signal(0)); err != nil {
		t.Errorf("le process devrait être vivant : %v", err)
	}
}

func TestLaunchCmd_ReturnsImmediately(t *testing.T) {
	start := time.Now()
	cmd, err := launchCmd(cfgFor("sleep 2"))
	if err != nil {
		t.Fatalf("erreur inattendue : %v", err)
	}
	defer stopCmd(cmd)

	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Errorf("launchCmd a bloqué %v", elapsed)
	}
}

func TestLaunchCmd_Quotes(t *testing.T) {
	cmd, err := launchCmd(cfgFor(`sh -c "sleep 1; exit 3"`))
	if err != nil {
		t.Fatalf("erreur inattendue : %v", err)
	}
	defer stopCmd(cmd)

	if len(cmd.Args) != 3 || cmd.Args[2] != "sleep 1; exit 3" {
		t.Errorf("arguments inattendus : %q", cmd.Args)
	}
}

func TestLaunchCmd_Errors(t *testing.T) {
	inputs := []string{
		"",
		"   ",
		`echo "abc`,
		"commande_qui_nexiste_pas",
		"/etc/passwd",
	}
	for _, in := range inputs {
		t.Run(in, func(t *testing.T) {
			cmd, err := launchCmd(cfgFor(in))
			if err == nil {
				stopCmd(cmd)
				t.Fatalf("une erreur était attendue pour %q", in)
			}
			if cmd != nil {
				t.Errorf("cmd devrait être nil, reçu %v", cmd)
			}
		})
	}
}

// ============================ launchCmd : WorkingDir ============================

func TestLaunchCmd_WorkingDir(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(t.TempDir(), "out.log")

	cfg := cfgFor("pwd")
	cfg.WorkingDir = dir
	cfg.StdoutLogfile = out

	if code := runToEnd(t, cfg); code != 0 {
		t.Fatalf("code = %d, attendu 0", code)
	}
	if got := strings.TrimSpace(readFile(t, out)); got != dir {
		t.Errorf("pwd = %q, attendu %q", got, dir)
	}
}

func TestLaunchCmd_WorkingDirInvalid(t *testing.T) {
	cfg := cfgFor("pwd")
	cfg.WorkingDir = "/dossier/inexistant"

	cmd, err := launchCmd(cfg)
	if err == nil {
		stopCmd(cmd)
		t.Fatal("une erreur était attendue pour un working dir inexistant")
	}
	if cmd != nil {
		t.Errorf("cmd devrait être nil, reçu %v", cmd)
	}
}

// ============================ launchCmd : Env ============================

func TestLaunchCmd_Env(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out.log")

	cfg := cfgFor("printenv MA_VAR")
	cfg.Env = map[string]string{"MA_VAR": "bonjour"}
	cfg.StdoutLogfile = out

	if code := runToEnd(t, cfg); code != 0 {
		t.Fatalf("code = %d, attendu 0", code)
	}
	if got := strings.TrimSpace(readFile(t, out)); got != "bonjour" {
		t.Errorf("MA_VAR = %q, attendu %q", got, "bonjour")
	}
}

// Une env définie dans la config ne doit pas effacer l'env hérité (PATH, HOME...).
func TestLaunchCmd_EnvKeepsParentEnv(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out.log")

	cfg := cfgFor("printenv PATH")
	cfg.Env = map[string]string{"MA_VAR": "x"}
	cfg.StdoutLogfile = out

	if code := runToEnd(t, cfg); code != 0 {
		t.Fatalf("code = %d, attendu 0 (PATH absent ?)", code)
	}
	if got := strings.TrimSpace(readFile(t, out)); got != os.Getenv("PATH") {
		t.Errorf("PATH = %q, attendu %q", got, os.Getenv("PATH"))
	}
}

// La valeur de la config doit l'emporter sur celle du parent.
func TestLaunchCmd_EnvOverridesParent(t *testing.T) {
	t.Setenv("MA_VAR", "parent")
	out := filepath.Join(t.TempDir(), "out.log")

	cfg := cfgFor("printenv MA_VAR")
	cfg.Env = map[string]string{"MA_VAR": "config"}
	cfg.StdoutLogfile = out

	runToEnd(t, cfg)
	if got := strings.TrimSpace(readFile(t, out)); got != "config" {
		t.Errorf("MA_VAR = %q, attendu %q", got, "config")
	}
}

// ============================ launchCmd : redirections ============================

func TestLaunchCmd_Stdout(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out.log")

	cfg := cfgFor("echo hello")
	cfg.StdoutLogfile = out

	runToEnd(t, cfg)
	if got := strings.TrimSpace(readFile(t, out)); got != "hello" {
		t.Errorf("stdout = %q, attendu %q", got, "hello")
	}
}

func TestLaunchCmd_Stderr(t *testing.T) {
	errFile := filepath.Join(t.TempDir(), "err.log")

	cfg := cfgFor("ls /inexistant")
	cfg.StderrLogfile = errFile

	if code := runToEnd(t, cfg); code == 0 {
		t.Error("ls /inexistant devrait échouer")
	}
	if got := readFile(t, errFile); got == "" {
		t.Error("stderr devrait contenir un message d'erreur")
	}
}

// stdout et stderr vont chacun dans leur propre fichier, sans se mélanger.
func TestLaunchCmd_StdoutAndStderrSeparated(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "out.log")
	errFile := filepath.Join(dir, "err.log")

	cfg := cfgFor(`sh -c "echo vers_out; echo vers_err >&2"`)
	cfg.StdoutLogfile = out
	cfg.StderrLogfile = errFile

	runToEnd(t, cfg)
	if got := strings.TrimSpace(readFile(t, out)); got != "vers_out" {
		t.Errorf("stdout = %q", got)
	}
	if got := strings.TrimSpace(readFile(t, errFile)); got != "vers_err" {
		t.Errorf("stderr = %q", got)
	}
}

// Le fichier est ouvert en append : un second lancement ne l'écrase pas.
func TestLaunchCmd_LogAppend(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out.log")

	cfg := cfgFor("echo hello")
	cfg.StdoutLogfile = out

	runToEnd(t, cfg)
	runToEnd(t, cfg)

	if got := readFile(t, out); got != "hello\nhello\n" {
		t.Errorf("contenu = %q, attendu deux lignes", got)
	}
}

// Sans fichier configuré : discard, pas de plantage, rien n'est créé.
func TestLaunchCmd_Discard(t *testing.T) {
	dir := t.TempDir()

	cfg := cfgFor(`sh -c "echo hello; echo oops >&2"`)
	cfg.WorkingDir = dir

	if code := runToEnd(t, cfg); code != 0 {
		t.Errorf("code = %d, attendu 0", code)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Errorf("aucun fichier ne devrait être créé, trouvé %d", len(entries))
	}
}

func TestLaunchCmd_LogfileInvalid(t *testing.T) {
	cfg := cfgFor("echo hello")
	cfg.StdoutLogfile = "/dossier/inexistant/out.log"

	cmd, err := launchCmd(cfg)
	if err == nil {
		stopCmd(cmd)
		t.Fatal("une erreur était attendue pour un stdout dans un dossier inexistant")
	}
	if cmd != nil {
		t.Errorf("cmd devrait être nil, reçu %v", cmd)
	}

	cfg = cfgFor("echo hello")
	cfg.StderrLogfile = "/dossier/inexistant/err.log"

	cmd, err = launchCmd(cfg)
	if err == nil {
		stopCmd(cmd)
		t.Fatal("une erreur était attendue pour un stderr dans un dossier inexistant")
	}
}

// Pas de fuite de descripteurs : après beaucoup de lancements qui échouent
// au Start(), le nombre de fd ouverts ne doit pas avoir grimpé.
func TestLaunchCmd_NoFdLeakOnStartError(t *testing.T) {
	countFds := func() int {
		entries, err := os.ReadDir("/proc/self/fd")
		if err != nil {
			t.Skip("/proc/self/fd indisponible")
		}
		return len(entries)
	}

	dir := t.TempDir()
	cfg := cfgFor("commande_qui_nexiste_pas")
	cfg.StdoutLogfile = filepath.Join(dir, "out.log")
	cfg.StderrLogfile = filepath.Join(dir, "err.log")

	before := countFds()
	for i := 0; i < 200; i++ {
		if cmd, err := launchCmd(cfg); err == nil {
			stopCmd(cmd)
		}
	}
	after := countFds()

	if after > before+5 {
		t.Errorf("fuite de descripteurs : %d avant, %d après", before, after)
	}
}

// ============================ launchCmd : umask ============================
// Ces tests modifient le umask du process : ne pas utiliser t.Parallel().

func TestLaunchCmd_Umask(t *testing.T) {
	tests := []struct {
		umask int
		mask  os.FileMode
	}{
		{0o077, 0o077},
		{0o022, 0o022},
		{0o000, 0o000}, // 000 est une valeur valide, pas « non défini »
	}
	for _, tc := range tests {
		t.Run(fmt.Sprintf("%04o", tc.umask), func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "created")

			cfg := cfgFor("touch " + target)
			cfg.Umask = tc.umask

			if code := runToEnd(t, cfg); code != 0 {
				t.Fatalf("touch a échoué, code = %d", code)
			}
			info, err := os.Stat(target)
			if err != nil {
				t.Fatalf("fichier non créé : %v", err)
			}
			want := os.FileMode(0o666) &^ tc.mask
			if got := info.Mode().Perm(); got != want {
				t.Errorf("droits = %v, attendu %v", got, want)
			}
		})
	}
}

// Les fichiers de log eux-mêmes doivent avoir les droits du umask de la config.
func TestLaunchCmd_UmaskAppliedToLogfiles(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out.log")

	cfg := cfgFor("echo hello")
	cfg.Umask = 0o077
	cfg.StdoutLogfile = out

	runToEnd(t, cfg)

	info, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("droits du log = %v, attendu -rw-------", got)
	}
}

// Après LaunchCmd, le umask du taskmaster doit être restauré.
func TestLaunchCmd_UmaskRestored(t *testing.T) {
	orig := syscall.Umask(0o022)
	defer syscall.Umask(orig)

	cfg := cfgFor("true")
	cfg.Umask = 0o077
	runToEnd(t, cfg)

	if cur := syscall.Umask(0o022); cur != 0o022 {
		t.Errorf("umask du parent = %04o, attendu 0022 (non restauré)", cur)
	}
}

// Même restauration quand le lancement échoue.
func TestLaunchCmd_UmaskRestoredOnError(t *testing.T) {
	orig := syscall.Umask(0o022)
	defer syscall.Umask(orig)

	cfg := cfgFor("commande_qui_nexiste_pas")
	cfg.Umask = 0o077
	if cmd, err := launchCmd(cfg); err == nil {
		stopCmd(cmd)
		t.Fatal("une erreur était attendue")
	}

	if cur := syscall.Umask(0o022); cur != 0o022 {
		t.Errorf("umask du parent = %04o, attendu 0022 (non restauré)", cur)
	}
}

func TestLaunchCmd_UmaskInvalid(t *testing.T) {
	for _, bad := range []int{0o1000, 0o7777} {
		t.Run(fmt.Sprintf("%04o", bad), func(t *testing.T) {
			cfg := cfgFor("true")
			cfg.Umask = bad

			cmd, err := launchCmd(cfg)
			if err == nil {
				stopCmd(cmd)
				t.Fatalf("une erreur était attendue pour umask %04o", bad)
			}
			if cmd != nil {
				t.Errorf("cmd devrait être nil, reçu %v", cmd)
			}
		})
	}
}

// Deux lancements simultanés avec des umask différents ne doivent pas se mélanger.
func TestLaunchCmd_UmaskConcurrent(t *testing.T) {
	const n = 20
	type result struct {
		path string
		want os.FileMode
		err  error
	}
	results := make(chan result, n)

	for i := 0; i < n; i++ {
		umask, mask := 0o077, os.FileMode(0o077)
		if i%2 == 1 {
			umask, mask = 0o022, os.FileMode(0o022)
		}
		go func(umask int, mask os.FileMode) {
			target := filepath.Join(t.TempDir(), "created")
			cfg := cfgFor("touch " + target)
			cfg.Umask = umask

			cmd, err := launchCmd(cfg)
			if err == nil {
				_, err = waitCmd(cmd)
			}
			results <- result{target, os.FileMode(0o666) &^ mask, err}
		}(umask, mask)
	}

	for i := 0; i < n; i++ {
		r := <-results
		if r.err != nil {
			t.Errorf("erreur : %v", r.err)
			continue
		}
		info, err := os.Stat(r.path)
		if err != nil {
			t.Errorf("fichier non créé : %v", err)
			continue
		}
		if got := info.Mode().Perm(); got != r.want {
			t.Errorf("droits = %v, attendu %v", got, r.want)
		}
	}
}

// ============================ waitCmd ============================

func TestWaitCmd_ExitCodes(t *testing.T) {
	tests := []struct {
		command string
		want    int
	}{
		{"true", 0},
		{"false", 1},
		{`sh -c "exit 3"`, 3},
		{`sh -c "exit 42"`, 42},
	}
	for _, tc := range tests {
		t.Run(tc.command, func(t *testing.T) {
			if code := runToEnd(t, cfgFor(tc.command)); code != tc.want {
				t.Errorf("code = %d, attendu %d", code, tc.want)
			}
		})
	}
}

func TestWaitCmd_KilledBySignal(t *testing.T) {
	cmd, err := launchCmd(cfgFor("sleep 10"))
	if err != nil {
		t.Fatal(err)
	}
	cmd.Process.Kill()
	code, err := waitCmd(cmd)
	if err != nil {
		t.Fatalf("erreur inattendue : %v", err)
	}
	if code != -1 {
		t.Errorf("code = %d, attendu -1 (tué par signal)", code)
	}
}

// ============================ processName ============================
func TestProcessName(t *testing.T) {
    tests := []struct {
        name     string
        program  string
        index    int
        numprocs int
        want     string
    }{
        {"un seul process, pas de suffixe", "nginx", 0, 1, "nginx"},
        {"numprocs 0 traité comme 1", "nginx", 0, 0, "nginx"},
        {"deux process, premier", "vogsphere", 0, 2, "vogsphere_0"},
        {"deux process, second", "vogsphere", 1, 2, "vogsphere_1"},
        {"dix process, dernier", "worker", 9, 10, "worker_9"},
        {"index à deux chiffres", "worker", 10, 11, "worker_10"},
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            got := processName(tt.program, tt.index, tt.numprocs)
            if got != tt.want {
                t.Errorf("processName(%q, %d, %d) = %q, want %q",
                    tt.program, tt.index, tt.numprocs, got, tt.want)
            }
        })
    }
}

func TestProcessNameUnique(t *testing.T) {
    seen := make(map[string]bool)
    for i := 0; i < 10; i++ {
        n := processName("vogsphere", i, 10)
        if seen[n] {
            t.Fatalf("nom en double : %q", n)
        }
        seen[n] = true
    }
}

// ============================ Status ============================

func TestProcess_InitialStatus(t *testing.T) {
	p := newTestProcess("true")
	p.Name = "vogsphere_0"

	s := p.Status()
	if s.Name != "vogsphere_0" {
		t.Errorf("Name = %q, attendu %q", s.Name, "vogsphere_0")
	}
	if s.State != Stopped || s.PID != 0 || s.Uptime != 0 {
		t.Errorf("statut initial inattendu : %+v", s)
	}
}

func TestProcess_StatusWhileRunning(t *testing.T) {
	p := newTestProcess("sleep 2")
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		syscall.Kill(p.Status().PID, syscall.SIGKILL)
		waitForState(t, p, Exited, 2*time.Second)
	}()

	s := p.Status()
	if s.State != Running {
		t.Fatalf("State = %s, attendu RUNNING", s.State)
	}
	if s.PID <= 0 {
		t.Fatalf("PID = %d, attendu > 0", s.PID)
	}

	time.Sleep(100 * time.Millisecond)
	if up := p.Status().Uptime; up < 100*time.Millisecond {
		t.Errorf("Uptime = %v, attendu >= 100ms", up)
	}
}

func TestProcess_StatusAfterExit(t *testing.T) {
	p := newTestProcess("true")
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	waitForState(t, p, Exited, 2*time.Second)

	s := p.Status()
	if s.PID != 0 {
		t.Errorf("PID après exit = %d, attendu 0", s.PID)
	}
	if s.Uptime != 0 {
		t.Errorf("Uptime après exit = %v, attendu 0", s.Uptime)
	}
}

// ============================ Start : cas normaux ============================

func TestProcess_StartExitCodes(t *testing.T) {
	tests := []struct {
		command string
		want    int
	}{
		{"true", 0},
		{"false", 1},
		{`sh -c "exit 3"`, 3},
		{`sh -c "exit 42"`, 42},
	}
	for _, tc := range tests {
		t.Run(tc.command, func(t *testing.T) {
			p := newTestProcess(tc.command)
			if err := p.Start(); err != nil {
				t.Fatal(err)
			}
			waitForState(t, p, Exited, 2*time.Second)
			if got := getExitCode(p); got != tc.want {
				t.Errorf("exitCode = %d, attendu %d", got, tc.want)
			}
		})
	}
}

func TestProcess_StartThenKilledBySignal(t *testing.T) {
	p := newTestProcess("sleep 10")
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(p.Status().PID, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	waitForState(t, p, Exited, 2*time.Second)

	if got := getExitCode(p); got != -1 {
		t.Errorf("exitCode = %d, attendu -1 (tué par signal)", got)
	}
}

func TestProcess_StartTwiceIsNoop(t *testing.T) {
	p := newTestProcess("sleep 1")
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	pid1 := p.Status().PID

	if err := p.Start(); err != nil {
		t.Fatalf("second Start : erreur %v", err)
	}
	if pid2 := p.Status().PID; pid2 != pid1 {
		t.Errorf("second Start a relancé un process : %d -> %d", pid1, pid2)
	}
	waitForState(t, p, Exited, 3*time.Second)
}

func TestProcess_RestartAfterExit(t *testing.T) {
	p := newTestProcess("true")
	var pids []int

	for i := 0; i < 3; i++ {
		if err := p.Start(); err != nil {
			t.Fatalf("lancement %d : %v", i, err)
		}
		pids = append(pids, p.Status().PID)
		waitForState(t, p, Exited, 2*time.Second)
	}
	if pids[0] == pids[1] && pids[1] == pids[2] {
		t.Errorf("les 3 lancements ont le même PID : %v", pids)
	}
}

func TestProcess_StartRedirectsStdout(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out.log")
	p := newTestProcess("echo hello")
	p.Cfg.StdoutLogfile = out

	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	waitForState(t, p, Exited, 2*time.Second)

	if got := strings.TrimSpace(readFile(t, out)); got != "hello" {
		t.Errorf("stdout = %q, attendu %q", got, "hello")
	}
}

// ============================ Start : erreurs ============================

func TestProcess_StartErrors(t *testing.T) {
	tests := []struct {
		name string
		mod  func(p *Process)
	}{
		{"commande vide", func(p *Process) { p.Cfg.Cmd = "" }},
		{"guillemet non fermé", func(p *Process) { p.Cfg.Cmd = `echo "abc` }},
		{"binaire inexistant", func(p *Process) { p.Cfg.Cmd = "commande_qui_nexiste_pas" }},
		{"umask invalide", func(p *Process) { p.Cfg.Umask = 0o1000 }},
		{"working dir inexistant", func(p *Process) { p.Cfg.WorkingDir = "/dossier/inexistant" }},
		{"logfile inexistant", func(p *Process) { p.Cfg.StdoutLogfile = "/dossier/inexistant/out.log" }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := newTestProcess("true")
			tc.mod(p)

			if err := p.Start(); err == nil {
				t.Fatal("une erreur était attendue")
			}
			s := p.Status()
			if s.State != Stopped || s.PID != 0 || s.Uptime != 0 {
				t.Errorf("statut après échec : %+v, attendu STOPPED / PID 0", s)
			}
		})
	}
}

// Après un lancement réussi puis un échec, aucune trace de l'ancien PID.
func TestProcess_StartFailureClearsOldPID(t *testing.T) {
	p := newTestProcess("true")
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	waitForState(t, p, Exited, 2*time.Second)

	p.Cfg.Cmd = "commande_qui_nexiste_pas"
	if err := p.Start(); err == nil {
		t.Fatal("une erreur était attendue")
	}
	if s := p.Status(); s.State != Stopped || s.PID != 0 {
		t.Errorf("statut = %+v, attendu STOPPED / PID 0", s)
	}
}

// Après un échec, un lancement valide doit à nouveau fonctionner.
func TestProcess_StartWorksAfterFailure(t *testing.T) {
	p := newTestProcess("commande_qui_nexiste_pas")
	if err := p.Start(); err == nil {
		t.Fatal("une erreur était attendue")
	}

	p.Cfg.Cmd = "true"
	if err := p.Start(); err != nil {
		t.Fatalf("Start après échec : %v", err)
	}
	waitForState(t, p, Exited, 2*time.Second)
}

// ============================ Concurrence ============================

// 20 Start() simultanés : un seul process doit réellement être lancé.
func TestProcess_ConcurrentStartLaunchesOnce(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out.log")
	p := newTestProcess(`sh -c "echo x; sleep 1"`)
	p.Cfg.StdoutLogfile = out

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := p.Start(); err != nil {
				t.Errorf("Start : %v", err)
			}
		}()
	}
	wg.Wait()

	waitForState(t, p, Exited, 3*time.Second)
	if n := strings.Count(readFile(t, out), "x"); n != 1 {
		t.Errorf("%d lancements, attendu 1", n)
	}
}

// À lancer avec -race : Status() lu en boucle pendant que le process vit et meurt.
func TestProcess_StatusConcurrentWithWatch(t *testing.T) {
	p := newTestProcess("sleep 0.3")
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-done:
					return
				default:
					p.Status()
				}
			}
		}()
	}

	waitForState(t, p, Exited, 3*time.Second)
	close(done)
	wg.Wait()
}

// Deux process indépendants : la mort du premier ne bloque ni ne modifie le second.
func TestProcess_IndependentProcesses(t *testing.T) {
	slow := newTestProcess("sleep 2")
	fast := newTestProcess("sleep 0.2")
	slow.Name, fast.Name = "slow_0", "fast_0"

	if err := slow.Start(); err != nil {
		t.Fatal(err)
	}
	if err := fast.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		syscall.Kill(slow.Status().PID, syscall.SIGKILL)
		waitForState(t, slow, Exited, 2*time.Second)
	}()

	start := time.Now()
	waitForState(t, fast, Exited, time.Second)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("fast détecté terminé après %v", elapsed)
	}
	if s := slow.Status().State; s != Running {
		t.Errorf("slow.State = %s, attendu RUNNING", s)
	}
}

// ============================ watchCmd ============================

// watchCmd appelée directement et de façon synchrone.
func TestWatchCmd_UpdatesState(t *testing.T) {
	cmd, err := launchCmd(config.ProgramConfig{Cmd: `sh -c "exit 7"`, Umask: -1})
	if err != nil {
		t.Fatal(err)
	}
	p := &Process{Name: "w_0", state: Running, cmd: cmd, pid: cmd.Process.Pid}

	done := make(chan struct{})
	p.watchCmd(cmd, done)
	select {
	case <-done:
	default:
		t.Error("done aurait dû être fermé")
	}

	if s := p.Status(); s.State != Exited || s.PID != 0 {
		t.Errorf("statut = %+v, attendu EXITED / PID 0", s)
	}
	if got := getExitCode(p); got != 7 {
		t.Errorf("exitCode = %d, attendu 7", got)
	}
}

// Un watcher « périmé » (le process a été relancé entre-temps) ne doit rien écraser.
func TestWatchCmd_StaleWatcherIgnored(t *testing.T) {
	oldCmd, err := launchCmd(config.ProgramConfig{Cmd: `sh -c "exit 7"`, Umask: -1})
	if err != nil {
		t.Fatal(err)
	}
	newCmd, err := launchCmd(config.ProgramConfig{Cmd: "sleep 2", Umask: -1})
	if err != nil {
		t.Fatal(err)
	}
	defer stopCmd(newCmd)

	// p suit maintenant newCmd ; oldCmd est un ancien lancement.
	p := &Process{Name: "w_0", state: Running, cmd: newCmd, pid: newCmd.Process.Pid}

	done := make(chan struct{})
	p.watchCmd(oldCmd, done)
	select {
	case <-done:
	default:
		t.Error("done aurait dû être fermé")
	}

	s := p.Status()
	if s.State != Running || s.PID != newCmd.Process.Pid {
		t.Errorf("statut = %+v, le watcher périmé n'aurait pas dû modifier l'état", s)
	}
	if got := getExitCode(p); got != 0 {
		t.Errorf("exitCode = %d, attendu 0 (inchangé)", got)
	}
}

// ============================ newProcesses ============================
func TestNewProcesses(t *testing.T) {
    tests := []struct {
        numprocs  int
        wantNames []string
    }{
        {0, []string{"web"}},
        {1, []string{"web"}},
        {3, []string{"web_0", "web_1", "web_2"}},
    }
    for _, tc := range tests {
        cfg := cfgFor("true")
        cfg.NumProcs = tc.numprocs

        procs := newProcesses("web", cfg)
        if len(procs) != len(tc.wantNames) {
            t.Fatalf("numprocs=%d : %d process, attendu %d", tc.numprocs, len(procs), len(tc.wantNames))
        }
        seen := map[*Process]bool{}
        for i, p := range procs {
            if p.Name != tc.wantNames[i] || p.Index != i {
                t.Errorf("process %d = %q (index %d), attendu %q", i, p.Name, p.Index, tc.wantNames[i])
            }
            if p.Status().State != Stopped {
                t.Errorf("%s : état %s, attendu STOPPED", p.Name, p.Status().State)
            }
            if seen[p] {
                t.Errorf("%s : pointeur en double", p.Name)
            }
            seen[p] = true
        }
    }
}

// ============================ Program ============================
func TestProgram_StartTwoProcesses(t *testing.T) {
    cfg := cfgFor("sleep 1")
    cfg.NumProcs = 2
    cfg.Umask = -1

    prog := newProgram("vogsphere", cfg)
    if err := prog.Start(); err != nil {
        t.Fatal(err)
    }

    st := prog.Status()
    if len(st) != 2 {
        t.Fatalf("%d statuts, attendu 2", len(st))
    }
    if st[0].Name != "vogsphere_0" || st[1].Name != "vogsphere_1" {
        t.Errorf("noms = %q, %q", st[0].Name, st[1].Name)
    }
    if st[0].PID <= 0 || st[1].PID <= 0 || st[0].PID == st[1].PID {
        t.Errorf("PID invalides ou identiques : %d, %d", st[0].PID, st[1].PID)
    }

    for _, proc := range prog.Processes {
        waitForState(t, proc, Exited, 3*time.Second)
    }
}

func TestProgram_StartCollectsAllErrors(t *testing.T) {
    cfg := cfgFor("commande_qui_nexiste_pas")
    cfg.NumProcs = 3
    cfg.Umask = -1

    prog := newProgram("bad", cfg)
    err := prog.Start()
    if err == nil {
        t.Fatal("une erreur était attendue")
    }
    for _, name := range []string{"bad_0", "bad_1", "bad_2"} {
        if !strings.Contains(err.Error(), name) {
            t.Errorf("l'erreur ne mentionne pas %s : %v", name, err)
        }
    }
}

// ============================ Manager ============================
func TestManager_ThreeProcesses(t *testing.T) {
    a := cfgFor("sleep 1"); a.Name = "vogsphere"; a.NumProcs = 2; a.Umask = -1
    b := cfgFor("sleep 1"); b.Name = "nginx"; b.Umask = -1

    m, err := New([]config.ProgramConfig{a, b})
    if err != nil {
        t.Fatal(err)
    }
    if got := len(m.Status()); got != 3 {
        t.Fatalf("%d process, attendu 3", got)
    }
    if err := m.Start([]string{"vogsphere", "nginx"}); err != nil {
        t.Fatal(err)
    }
}