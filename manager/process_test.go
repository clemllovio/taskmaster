package manager

import (
	"slices"
	"testing"
	"os/exec"
	"syscall"
	"time"
	"taskmaster/config"
)

// --------------------------- Tests for splitCmd ---------------------------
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
				return // inutile de vérifier le reste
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

// --------------------------- Tests for startCmd ---------------------------
func cfgFor(command string) config.ProgramConfig {
    return config.ProgramConfig{Cmd: command}
}

func stopCmd(cmd *exec.Cmd) {
    cmd.Process.Kill()
    cmd.Wait()
}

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

// --------------------------- Tests for waitCmd ---------------------------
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
			cmd, err := startCmd(cfgFor(tc.command))
			if err != nil {
				t.Fatalf("startCmd : %v", err)
			}
			code, err := waitCmd(cmd)
			if err != nil {
				t.Fatalf("waitCmd : %v", err)
			}
			if code != tc.want {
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