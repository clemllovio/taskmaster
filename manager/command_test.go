package manager

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"taskmaster/config"
)

func TestBuildCmd(t *testing.T) {
	cfg := config.ProgramConfig{
		Cmd:        `echo "hello world"`,
		WorkingDir: t.TempDir(),
		Env:        map[string]string{"TASKMASTER_TEST": "value"},
	}

	cmd, err := buildCmd(cfg)
	if err != nil {
		t.Fatalf("buildCmd() returned an unexpected error: %v", err)
	}
	if cmd.Path == "" {
		t.Fatal("buildCmd() did not set the executable path")
	}
	if cmd.Args[0] != "echo" {
		t.Errorf("buildCmd() executable = %q; want %q", cmd.Args[0], "echo")
	}
	if len(cmd.Args) != 2 || cmd.Args[1] != "hello world" {
		t.Errorf("buildCmd() arguments = %#v; want %#v", cmd.Args, []string{"echo", "hello world"})
	}
	if cmd.Dir != cfg.WorkingDir {
		t.Errorf("buildCmd() working directory = %q; want %q", cmd.Dir, cfg.WorkingDir)
	}

	found := false
	for _, env := range cmd.Env {
		if env == "TASKMASTER_TEST=value" {
			found = true
			break
		}
	}
	if !found {
		t.Error("buildCmd() did not include the configured environment variable")
	}
}

func TestBuildCmdParseError(t *testing.T) {
	cfg := config.ProgramConfig{Cmd: `echo "unterminated`}

	cmd, err := buildCmd(cfg)
	if err != errUnclosedQuote {
		t.Fatalf("buildCmd() error = %v; want %v", err, errUnclosedQuote)
	}
	if cmd != nil {
		t.Errorf("buildCmd() command = %#v; want nil", cmd)
	}
}

func TestBuildCmdWithoutWorkingDirOrEnvironment(t *testing.T) {
	cmd, err := buildCmd(config.ProgramConfig{Cmd: "printf test"})
	if err != nil {
		t.Fatalf("buildCmd() returned an unexpected error: %v", err)
	}
	if cmd.Dir != "" {
		t.Errorf("buildCmd() working directory = %q; want empty", cmd.Dir)
	}
	if cmd.Env != nil {
		t.Errorf("buildCmd() environment = %#v; want nil", cmd.Env)
	}
}

func TestOpenLogFile(t *testing.T) {
	t.Run("empty path", func(t *testing.T) {
		file, err := openLogFile("")
		if err != nil {
			t.Fatalf("openLogFile() returned an unexpected error: %v", err)
		}
		if file != nil {
			t.Fatalf("openLogFile() file = %v; want nil", file)
		}
	})

	t.Run("creates and appends", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "output.log")

		first, err := openLogFile(path)
		if err != nil {
			t.Fatalf("openLogFile() returned an unexpected error: %v", err)
		}
		if _, err := first.WriteString("first\n"); err != nil {
			t.Fatalf("WriteString() returned an unexpected error: %v", err)
		}
		closeLogFile(first)

		second, err := openLogFile(path)
		if err != nil {
			t.Fatalf("openLogFile() returned an unexpected error: %v", err)
		}
		if _, err := second.WriteString("second\n"); err != nil {
			t.Fatalf("WriteString() returned an unexpected error: %v", err)
		}
		closeLogFile(second)

		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile() returned an unexpected error: %v", err)
		}
		if got, want := string(content), "first\nsecond\n"; got != want {
			t.Errorf("log content = %q; want %q", got, want)
		}
	})

	t.Run("invalid directory", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "missing", "output.log")
		file, err := openLogFile(path)
		if err == nil {
			closeLogFile(file)
			t.Fatal("openLogFile() returned no error for a missing parent directory")
		}
		if file != nil {
			t.Errorf("openLogFile() file = %v; want nil", file)
		}
	})
}

func TestCloseLogFile(t *testing.T) {
	closeLogFile(nil)

	file, err := os.CreateTemp(t.TempDir(), "close-test")
	if err != nil {
		t.Fatalf("CreateTemp() returned an unexpected error: %v", err)
	}
	closeLogFile(file)

	if _, err := file.WriteString("closed"); err == nil {
		t.Fatal("writing to a closed log file unexpectedly succeeded")
	}
}

func TestBuildAndStartCmd(t *testing.T) {
	t.Run("starts command and sets working directory", func(t *testing.T) {
		dir := t.TempDir()
		stdoutPath := filepath.Join(dir, "stdout.log")
		cmd, err := buildAndStartCmd(config.ProgramConfig{
			Cmd:           `sh -c 'pwd'`,
			WorkingDir:    dir,
			Umask:         -1,
			StdoutLogfile: stdoutPath,
		})
		if err != nil {
			t.Fatalf("buildAndStartCmd() returned an unexpected error: %v", err)
		}
		if err := cmd.Wait(); err != nil {
			t.Fatalf("command Wait() returned an unexpected error: %v", err)
		}

		content, err := os.ReadFile(stdoutPath)
		if err != nil {
			t.Fatalf("ReadFile() returned an unexpected error: %v", err)
		}
		if got := strings.TrimSpace(string(content)); got != dir {
			t.Errorf("stdout = %q; want %q", got, dir)
		}
	})

	t.Run("starts command with configured environment", func(t *testing.T) {
		stdoutPath := filepath.Join(t.TempDir(), "stdout.log")
		cmd, err := buildAndStartCmd(config.ProgramConfig{
			Cmd:           `sh -c 'printf %s "$TASKMASTER_TEST"'`,
			Umask:         -1,
			StdoutLogfile: stdoutPath,
			Env:           map[string]string{"TASKMASTER_TEST": "configured-value"},
		})
		if err != nil {
			t.Fatalf("buildAndStartCmd() returned an unexpected error: %v", err)
		}
		if err := cmd.Wait(); err != nil {
			t.Fatalf("command Wait() returned an unexpected error: %v", err)
		}

		content, err := os.ReadFile(stdoutPath)
		if err != nil {
			t.Fatalf("ReadFile() returned an unexpected error: %v", err)
		}
		if got, want := string(content), "configured-value"; got != want {
			t.Errorf("stdout = %q; want %q", got, want)
		}
	})

	t.Run("redirects stderr", func(t *testing.T) {
		stderrPath := filepath.Join(t.TempDir(), "stderr.log")
		cmd, err := buildAndStartCmd(config.ProgramConfig{
			Cmd:           `sh -c 'echo error-message >&2'`,
			Umask:         -1,
			StderrLogfile: stderrPath,
		})
		if err != nil {
			t.Fatalf("buildAndStartCmd() returned an unexpected error: %v", err)
		}
		if err := cmd.Wait(); err != nil {
			t.Fatalf("command Wait() returned an unexpected error: %v", err)
		}

		content, err := os.ReadFile(stderrPath)
		if err != nil {
			t.Fatalf("ReadFile() returned an unexpected error: %v", err)
		}
		if got, want := strings.TrimSpace(string(content)), "error-message"; got != want {
			t.Errorf("stderr = %q; want %q", got, want)
		}
	})

	t.Run("rejects invalid umask", func(t *testing.T) {
		cmd, err := buildAndStartCmd(config.ProgramConfig{
			Cmd:   "echo test",
			Umask: 0o1000,
		})
		if err == nil {
			t.Fatal("buildAndStartCmd() returned no error for an invalid umask")
		}
		if cmd != nil {
			t.Errorf("buildAndStartCmd() command = %#v; want nil", cmd)
		}
		if !strings.Contains(err.Error(), "invalid umask value") {
			t.Errorf("buildAndStartCmd() error = %q; want invalid umask message", err)
		}
	})

	t.Run("returns command start error", func(t *testing.T) {
		cmd, err := buildAndStartCmd(config.ProgramConfig{
			Cmd:   "/taskmaster/path/that/does/not/exist",
			Umask: -1,
		})
		if err == nil {
			t.Fatal("buildAndStartCmd() returned no error for a missing executable")
		}
		if cmd != nil {
			t.Errorf("buildAndStartCmd() command = %#v; want nil", cmd)
		}
	})

	t.Run("returns parser error", func(t *testing.T) {
		cmd, err := buildAndStartCmd(config.ProgramConfig{
			Cmd:   `echo "unterminated`,
			Umask: -1,
		})
		if err != errUnclosedQuote {
			t.Fatalf("buildAndStartCmd() error = %v; want %v", err, errUnclosedQuote)
		}
		if cmd != nil {
			t.Errorf("buildAndStartCmd() command = %#v; want nil", cmd)
		}
	})
}
