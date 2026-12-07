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
	cmd, err := startCmd(cfg)
	if err != nil {
		t.Fatalf("startCmd : %v", err)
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

// ============================ startCmd : base ============================

func TestStartCmd_Valid(t *testing.T) {
	cmd, err := startCmd(cfgFor("sleep 2"))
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

func TestStartCmd_ReturnsImmediately(t *testing.T) {
	start := time.Now()
	cmd, err := startCmd(cfgFor("sleep 2"))
	if err != nil {
		t.Fatalf("erreur inattendue : %v", err)
	}
	defer stopCmd(cmd)

	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Errorf("startCmd a bloqué %v", elapsed)
	}
}

func TestStartCmd_Quotes(t *testing.T) {
	cmd, err := startCmd(cfgFor(`sh -c "sleep 1; exit 3"`))
	if err != nil {
		t.Fatalf("erreur inattendue : %v", err)
	}
	defer stopCmd(cmd)

	if len(cmd.Args) != 3 || cmd.Args[2] != "sleep 1; exit 3" {
		t.Errorf("arguments inattendus : %q", cmd.Args)
	}
}

func TestStartCmd_Errors(t *testing.T) {
	inputs := []string{
		"",
		"   ",
		`echo "abc`,
		"commande_qui_nexiste_pas",
		"/etc/passwd",
	}
	for _, in := range inputs {
		t.Run(in, func(t *testing.T) {
			cmd, err := startCmd(cfgFor(in))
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

// ============================ startCmd : WorkingDir ============================

func TestStartCmd_WorkingDir(t *testing.T) {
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

func TestStartCmd_WorkingDirInvalid(t *testing.T) {
	cfg := cfgFor("pwd")
	cfg.WorkingDir = "/dossier/inexistant"

	cmd, err := startCmd(cfg)
	if err == nil {
		stopCmd(cmd)
		t.Fatal("une erreur était attendue pour un working dir inexistant")
	}
	if cmd != nil {
		t.Errorf("cmd devrait être nil, reçu %v", cmd)
	}
}

// ============================ startCmd : Env ============================

func TestStartCmd_Env(t *testing.T) {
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
func TestStartCmd_EnvKeepsParentEnv(t *testing.T) {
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
func TestStartCmd_EnvOverridesParent(t *testing.T) {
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

// ============================ startCmd : redirections ============================

func TestStartCmd_Stdout(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out.log")

	cfg := cfgFor("echo hello")
	cfg.StdoutLogfile = out

	runToEnd(t, cfg)
	if got := strings.TrimSpace(readFile(t, out)); got != "hello" {
		t.Errorf("stdout = %q, attendu %q", got, "hello")
	}
}

func TestStartCmd_Stderr(t *testing.T) {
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
func TestStartCmd_StdoutAndStderrSeparated(t *testing.T) {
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
func TestStartCmd_LogAppend(t *testing.T) {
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
func TestStartCmd_Discard(t *testing.T) {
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

func TestStartCmd_LogfileInvalid(t *testing.T) {
	cfg := cfgFor("echo hello")
	cfg.StdoutLogfile = "/dossier/inexistant/out.log"

	cmd, err := startCmd(cfg)
	if err == nil {
		stopCmd(cmd)
		t.Fatal("une erreur était attendue pour un stdout dans un dossier inexistant")
	}
	if cmd != nil {
		t.Errorf("cmd devrait être nil, reçu %v", cmd)
	}

	cfg = cfgFor("echo hello")
	cfg.StderrLogfile = "/dossier/inexistant/err.log"

	cmd, err = startCmd(cfg)
	if err == nil {
		stopCmd(cmd)
		t.Fatal("une erreur était attendue pour un stderr dans un dossier inexistant")
	}
}

// Pas de fuite de descripteurs : après beaucoup de lancements qui échouent
// au Start(), le nombre de fd ouverts ne doit pas avoir grimpé.
func TestStartCmd_NoFdLeakOnStartError(t *testing.T) {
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
		if cmd, err := startCmd(cfg); err == nil {
			stopCmd(cmd)
		}
	}
	after := countFds()

	if after > before+5 {
		t.Errorf("fuite de descripteurs : %d avant, %d après", before, after)
	}
}

// ============================ startCmd : umask ============================
// Ces tests modifient le umask du process : ne pas utiliser t.Parallel().

func TestStartCmd_Umask(t *testing.T) {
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
func TestStartCmd_UmaskAppliedToLogfiles(t *testing.T) {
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

// Après startCmd, le umask du taskmaster doit être restauré.
func TestStartCmd_UmaskRestored(t *testing.T) {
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
func TestStartCmd_UmaskRestoredOnError(t *testing.T) {
	orig := syscall.Umask(0o022)
	defer syscall.Umask(orig)

	cfg := cfgFor("commande_qui_nexiste_pas")
	cfg.Umask = 0o077
	if cmd, err := startCmd(cfg); err == nil {
		stopCmd(cmd)
		t.Fatal("une erreur était attendue")
	}

	if cur := syscall.Umask(0o022); cur != 0o022 {
		t.Errorf("umask du parent = %04o, attendu 0022 (non restauré)", cur)
	}
}

func TestStartCmd_UmaskInvalid(t *testing.T) {
	for _, bad := range []int{0o1000, 0o7777} {
		t.Run(fmt.Sprintf("%04o", bad), func(t *testing.T) {
			cfg := cfgFor("true")
			cfg.Umask = bad

			cmd, err := startCmd(cfg)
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
func TestStartCmd_UmaskConcurrent(t *testing.T) {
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

			cmd, err := startCmd(cfg)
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
	cmd, err := startCmd(cfgFor("sleep 10"))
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
