package manager

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"taskmaster/config"
)

func testConfig(command string) config.ProgramConfig {
	return config.ProgramConfig{Cmd: command, Umask: -1}
}

func waitForDone(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("process did not finish in time")
	}
}

func TestSplitCmd(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		program string
		args    []string
		wantErr error
	}{
		{name: "plain command", input: "echo hello world", program: "echo", args: []string{"hello", "world"}},
		{name: "whitespace", input: " \techo  hello\n", program: "echo", args: []string{"hello"}},
		{name: "quoted and concatenated words", input: `echo pre" middle" 'last word'`, program: "echo", args: []string{"pre middle", "last word"}},
		{name: "empty quoted argument", input: `echo ""`, program: "echo", args: []string{""}},
		{name: "escaped characters", input: `echo a\ b "c\"d"`, program: "echo", args: []string{"a b", `c"d`}},
		{name: "unicode", input: "echo été", program: "echo", args: []string{"été"}},
		{name: "empty input", input: "", wantErr: errEmptyCmd},
		{name: "whitespace only", input: " \t\n", wantErr: errEmptyCmd},
		{name: "empty program", input: `""`, wantErr: errEmptyCmd},
		{name: "trailing backslash", input: `echo \`, wantErr: errTrailingBackslash},
		{name: "unclosed single quote", input: "echo 'unfinished", wantErr: errUnclosedQuote},
		{name: "unclosed double quote", input: `echo "unfinished`, wantErr: errUnclosedQuote},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			program, args, err := splitCmd(tt.input)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("splitCmd() error = %v, want %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if program != tt.program {
				t.Errorf("program = %q, want %q", program, tt.program)
			}
			if fmt.Sprint(args) != fmt.Sprint(tt.args) {
				t.Errorf("args = %#v, want %#v", args, tt.args)
			}
		})
	}
}

func TestProcessName(t *testing.T) {
	tests := []struct {
		name     string
		index    int
		numprocs int
		want     string
	}{
		{name: "single process", index: 0, numprocs: 1, want: "worker"},
		{name: "multiple processes", index: 2, numprocs: 4, want: "worker_2"},
		{name: "zero processes", index: 0, numprocs: 0, want: "worker"},
		{name: "negative process count", index: 1, numprocs: -1, want: "worker"},
	}

	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			if got := processName("worker", tt.index, tt.numprocs); got != tt.want {
				t.Fatalf("processName() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNewProcesses(t *testing.T) {
	tests := []struct {
		name     string
		numprocs int
		want     []string
	}{
		{name: "single process", numprocs: 1, want: []string{"api"}},
		{name: "multiple processes", numprocs: 3, want: []string{"api_0", "api_1", "api_2"}},
		{name: "zero is clamped to one", numprocs: 0, want: []string{"api"}},
		{name: "negative is clamped to one", numprocs: -2, want: []string{"api"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := config.ProgramConfig{NumProcs: tt.numprocs}
			processes := newProcesses("api", cfg)
			if len(processes) != len(tt.want) {
				t.Fatalf("got %d processes, want %d", len(processes), len(tt.want))
			}
			for i, process := range processes {
				if process.Name != tt.want[i] || process.Index != i {
					t.Errorf("process %d = {%q, %d}, want {%q, %d}", i, process.Name, process.Index, tt.want[i], i)
				}
				if process.Cfg.NumProcs != tt.numprocs || process.state != Stopped {
					t.Errorf("process %d has config/state (%d, %s), want (%d, %s)", i, process.Cfg.NumProcs, process.state, tt.numprocs, Stopped)
				}
			}
		})
	}
}

func TestBuildCmd(t *testing.T) {
	workDir := t.TempDir()
	t.Setenv("TASKMASTER_PARENT_VALUE", "from-parent")
	cfg := testConfig(`/bin/sh -c "printf '%s|%s|%s' \"$TASKMASTER_PARENT_VALUE\" \"$TASKMASTER_CONFIG_VALUE\" \"$PWD\""`)
	cfg.WorkingDir = workDir
	cfg.Env = map[string]string{
		"TASKMASTER_CONFIG_VALUE": "from-config",
		"TASKMASTER_PARENT_VALUE": "overridden",
	}

	cmd, err := buildCmd(cfg)
	if err != nil {
		t.Fatalf("buildCmd() error = %v", err)
	}
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("command output: %v", err)
	}

	want := "overridden|from-config|" + workDir
	if got := string(output); got != want {
		t.Errorf("command output = %q, want %q", got, want)
	}

	if _, err := buildCmd(testConfig(`"`)); !errors.Is(err, errUnclosedQuote) {
		t.Errorf("buildCmd() error = %v, want %v", err, errUnclosedQuote)
	}
}

func TestOpenLogFile(t *testing.T) {
	if file, err := openLogFile(""); err != nil || file != nil {
		t.Fatalf("openLogFile(empty) = (%v, %v), want (nil, nil)", file, err)
	}

	path := filepath.Join(t.TempDir(), "output.log")
	file, err := openLogFile(path)
	if err != nil {
		t.Fatalf("openLogFile() error = %v", err)
	}
	if _, err := file.WriteString("first"); err != nil {
		t.Fatalf("write first content: %v", err)
	}
	closeLogFile(file)
	closeLogFile(nil)

	file, err = openLogFile(path)
	if err != nil {
		t.Fatalf("reopen log: %v", err)
	}
	if _, err := file.WriteString(" second"); err != nil {
		t.Fatalf("append content: %v", err)
	}
	closeLogFile(file)

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	if string(content) != "first second" {
		t.Errorf("log content = %q, want %q", content, "first second")
	}

	if _, err := openLogFile(filepath.Join(t.TempDir(), "missing", "output.log")); err == nil {
		t.Fatal("openLogFile() succeeded for a missing parent directory")
	}
}

func TestLaunchCmdLogsAndUmask(t *testing.T) {
	dir := t.TempDir()
	stdoutPath := filepath.Join(dir, "stdout.log")
	stderrPath := filepath.Join(dir, "stderr.log")
	cfg := testConfig(`/bin/sh -c "printf out; printf err >&2; touch created"`)
	cfg.WorkingDir = dir
	cfg.StdoutLogfile = stdoutPath
	cfg.StderrLogfile = stderrPath
	cfg.Umask = 0o027

	cmd, err := launchCmd(cfg)
	if err != nil {
		t.Fatalf("launchCmd() error = %v", err)
	}
	if _, err := waitCmd(cmd); err != nil {
		t.Fatalf("waitCmd() error = %v", err)
	}

	for path, want := range map[string]string{stdoutPath: "out", stderrPath: "err"} {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if string(content) != want {
			t.Errorf("%s content = %q, want %q", path, content, want)
		}
	}

	info, err := os.Stat(filepath.Join(dir, "created"))
	if err != nil {
		t.Fatalf("command did not create working-directory file: %v", err)
	}
	if got, want := info.Mode().Perm(), os.FileMode(0o640); got != want {
		t.Errorf("created file mode = %04o, want %04o", got, want)
	}
}

func TestLaunchCmdErrorsAndRestoresUmask(t *testing.T) {
	cfg := testConfig(" ")
	if _, err := launchCmd(cfg); !errors.Is(err, errEmptyCmd) {
		t.Errorf("launchCmd(empty command) error = %v, want %v", err, errEmptyCmd)
	}

	cfg = testConfig("/bin/true")
	cfg.StdoutLogfile = filepath.Join(t.TempDir(), "missing", "stdout.log")
	if _, err := launchCmd(cfg); err == nil {
		t.Fatal("launchCmd() succeeded with an invalid stdout logfile")
	}

	stdoutPath := filepath.Join(t.TempDir(), "stdout.log")
	cfg = testConfig("/bin/true")
	cfg.StdoutLogfile = stdoutPath
	cfg.StderrLogfile = filepath.Join(t.TempDir(), "missing", "stderr.log")
	if _, err := launchCmd(cfg); err == nil {
		t.Fatal("launchCmd() succeeded with an invalid stderr logfile")
	}
	if _, err := os.Stat(stdoutPath); err != nil {
		t.Errorf("stdout logfile was not opened before stderr failed: %v", err)
	}

	cfg = testConfig("/path/that/does/not/exist")
	if _, err := launchCmd(cfg); err == nil {
		t.Fatal("launchCmd() succeeded for a nonexistent executable")
	}

	cfg = testConfig("/bin/true")
	cfg.Umask = 0o1000
	before := syscall.Umask(0)
	syscall.Umask(before)
	if _, err := launchCmd(cfg); err == nil || !strings.Contains(err.Error(), "invalid umask") {
		t.Errorf("launchCmd(invalid umask) error = %v, want invalid umask error", err)
	}
	after := syscall.Umask(0)
	syscall.Umask(after)
	if after != before {
		t.Errorf("umask after failed launch = %04o, want restored value %04o", after, before)
	}
}

func TestWaitCmdExitCodes(t *testing.T) {
	for _, tt := range []struct {
		command string
		want    int
	}{
		{command: "/bin/true", want: 0},
		{command: `/bin/sh -c "exit 7"`, want: 7},
	} {
		t.Run(tt.command, func(t *testing.T) {
			cmd, err := launchCmd(testConfig(tt.command))
			if err != nil {
				t.Fatalf("launchCmd() error = %v", err)
			}
			got, err := waitCmd(cmd)
			if err != nil {
				t.Fatalf("waitCmd() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("exit code = %d, want %d", got, tt.want)
			}
		})
	}

	if code, err := waitCmd(exec.Command("/bin/true")); code != -1 || err == nil {
		t.Errorf("waitCmd(unstarted) = (%d, %v), want (-1, error)", code, err)
	}
}

func TestProcessStatusAndStart(t *testing.T) {
	process := &Process{Name: "worker", Cfg: testConfig("/bin/sleep 1"), state: Stopped}
	initial := process.Status()
	if initial.Name != "worker" || initial.State != Stopped || initial.PID != 0 || initial.Uptime != 0 {
		t.Fatalf("initial status = %+v, want stopped with no pid or uptime", initial)
	}

	if err := process.Start(); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	running := process.Status()
	if running.State != Running || running.PID <= 0 || running.Uptime < 0 {
		t.Fatalf("running status = %+v", running)
	}
	firstPID := running.PID

	if err := process.Start(); err != nil {
		t.Fatalf("second Start() error = %v", err)
	}
	if got := process.Status().PID; got != firstPID {
		t.Errorf("second Start() changed pid from %d to %d", firstPID, got)
	}

	process.mutex.Lock()
	done := process.done
	process.mutex.Unlock()
	waitForDone(t, done)

	exited := process.Status()
	if exited.State != Exited || exited.PID != 0 || exited.Uptime != 0 {
		t.Errorf("status after command exit = %+v, want exited with no pid or uptime", exited)
	}
	process.mutex.Lock()
	exitCode := process.exitCode
	process.mutex.Unlock()
	if exitCode != 0 {
		t.Errorf("exit code = %d, want 0", exitCode)
	}
}

func TestProcessStartFailureCanRetry(t *testing.T) {
	process := &Process{Name: "worker", Cfg: testConfig("/missing/executable"), state: Stopped, pid: 123}
	if err := process.Start(); err == nil {
		t.Fatal("Start() succeeded for a nonexistent executable")
	}
	status := process.Status()
	if status.State != Stopped || status.PID != 0 {
		t.Errorf("status after failed Start() = %+v, want stopped with pid 0", status)
	}

	process.Cfg.Cmd = "/bin/true"
	if err := process.Start(); err != nil {
		t.Fatalf("Start() retry error = %v", err)
	}
	process.mutex.Lock()
	done := process.done
	process.mutex.Unlock()
	waitForDone(t, done)
}

func TestProcessConcurrentStartLaunchesOnce(t *testing.T) {
	process := &Process{Name: "worker", Cfg: testConfig("/bin/sleep 1"), state: Stopped}
	const callers = 8
	var wg sync.WaitGroup
	errs := make(chan error, callers)
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- process.Start()
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("concurrent Start() error = %v", err)
		}
	}

	process.mutex.Lock()
	cmd, done := process.cmd, process.done
	process.mutex.Unlock()
	if cmd == nil || done == nil {
		t.Fatal("successful concurrent Start() did not initialize command and done channel")
	}
	waitForDone(t, done)
	if got := process.Status().State; got != Exited {
		t.Errorf("state after process completion = %s, want %s", got, Exited)
	}
}

func TestWatchCmdIgnoresStaleProcess(t *testing.T) {
	cmd, err := launchCmd(testConfig("/bin/true"))
	if err != nil {
		t.Fatalf("launchCmd() error = %v", err)
	}
	done := make(chan struct{})
	process := &Process{Name: "worker", state: Running, pid: cmd.Process.Pid}
	go process.watchCmd(cmd, done)
	waitForDone(t, done)

	status := process.Status()
	if status.State != Running || status.PID != cmd.Process.Pid {
		t.Errorf("stale watcher changed process status to %+v", status)
	}
}

func TestProgramStartAndStatus(t *testing.T) {
	program := newProgram("worker", config.ProgramConfig{NumProcs: 2, Cmd: "/bin/sleep 1", Umask: -1})
	if err := program.Start(); err != nil {
		t.Fatalf("Program.Start() error = %v", err)
	}
	statuses := program.Status()
	if len(statuses) != 2 {
		t.Fatalf("Program.Status() returned %d entries, want 2", len(statuses))
	}
	for i, status := range statuses {
		if status.Name != fmt.Sprintf("worker_%d", i) || status.State != Running || status.PID <= 0 {
			t.Errorf("status %d = %+v", i, status)
		}
	}
	for _, process := range program.Processes {
		process.mutex.Lock()
		done := process.done
		process.mutex.Unlock()
		waitForDone(t, done)
	}
}

func TestProgramStartCollectsProcessErrors(t *testing.T) {
	program := newProgram("broken", config.ProgramConfig{NumProcs: 2, Cmd: "/missing/executable"})
	err := program.Start()
	if err == nil {
		t.Fatal("Program.Start() succeeded for invalid executable")
	}
	for _, name := range []string{"broken_0", "broken_1"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("Program.Start() error %q does not mention %s", err, name)
		}
	}
}

func TestManagerNewStatusAndStart(t *testing.T) {
	if _, err := New([]config.ProgramConfig{{Cmd: "/bin/true"}}); err == nil || !strings.Contains(err.Error(), "without a name") {
		t.Errorf("New(missing name) error = %v", err)
	}
	if _, err := New([]config.ProgramConfig{{Name: "api"}, {Name: "api"}}); err == nil || !strings.Contains(err.Error(), "duplicate program name") {
		t.Errorf("New(duplicate names) error = %v", err)
	}

	m, err := New([]config.ProgramConfig{
		{Name: "zeta", Cmd: "/bin/sleep 1", Umask: -1},
		{Name: "alpha", Cmd: "/bin/sleep 1", NumProcs: 2, Umask: -1},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := m.Start([]string{"zeta", "unknown", "alpha"}); err == nil || !strings.Contains(err.Error(), "unknown program") {
		t.Errorf("Start() error = %v, want unknown-program error", err)
	}

	statuses := m.Status()
	if len(statuses) != 3 {
		t.Fatalf("Status() returned %d entries, want 3", len(statuses))
	}
	names := []string{statuses[0].Name, statuses[1].Name, statuses[2].Name}
	if got, want := strings.Join(names, ","), "alpha_0,alpha_1,zeta"; got != want {
		t.Errorf("sorted status names = %q, want %q", got, want)
	}

	if err := m.Start([]string{"alpha"}); err != nil {
		t.Errorf("Start(known program) error = %v", err)
	}
	for _, status := range m.Status() {
		if status.State != Running {
			t.Errorf("status after successful Start() = %+v, want running", status)
		}
	}

	for _, program := range []string{"zeta", "alpha"} {
		for _, status := range m.Status() {
			if status.Name == program || strings.HasPrefix(status.Name, program+"_") {
				managerImpl := m.(*manager)
				proc := managerImpl.programs[program].Processes
				for _, process := range proc {
					process.mutex.Lock()
					done := process.done
					process.mutex.Unlock()
					waitForDone(t, done)
				}
				break
			}
		}
	}
}

func TestManagerStartCollectsProgramErrors(t *testing.T) {
	m, err := New([]config.ProgramConfig{
		{Name: "broken", Cmd: "/missing/executable"},
		{Name: "healthy", Cmd: "/bin/sleep 1", Umask: -1},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := m.Start([]string{"broken", "healthy"}); err == nil || !strings.Contains(err.Error(), "broken") {
		t.Errorf("Start() error = %v, want error for broken program", err)
	}
	statuses := m.Status()
	if len(statuses) != 2 || statuses[0].State != Stopped || statuses[1].State != Running {
		t.Errorf("statuses after partial start = %+v, want broken stopped and healthy running", statuses)
	}

	managerImpl := m.(*manager)
	process := managerImpl.programs["healthy"].Processes[0]
	process.mutex.Lock()
	done := process.done
	process.mutex.Unlock()
	waitForDone(t, done)
}

func TestManagerPlaceholderMethods(t *testing.T) {
	m, err := New(nil)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := m.Stop(nil); err == nil || err.Error() != "not implemented" {
		t.Errorf("Stop() error = %v, want not implemented", err)
	}
	if err := m.Restart(nil); err == nil || err.Error() != "not implemented" {
		t.Errorf("Restart() error = %v, want not implemented", err)
	}
	if err := m.Reload(nil); err == nil || err.Error() != "not implemented" {
		t.Errorf("Reload() error = %v, want not implemented", err)
	}
	if err := m.Shutdown(); err == nil || err.Error() != "not implemented" {
		t.Errorf("Shutdown() error = %v, want not implemented", err)
	}
}

func TestExportedErrorsAndStates(t *testing.T) {
	for _, tt := range []struct {
		err  error
		want string
	}{
		{err: ErrUnknownProgram, want: "unknown program"},
		{err: ErrAlreadyRunning, want: "already running"},
		{err: ErrNotRunning, want: "not running"},
	} {
		if tt.err == nil || tt.err.Error() != tt.want {
			t.Errorf("error = %v, want %q", tt.err, tt.want)
		}
	}

	states := []State{Stopped, Starting, Running, Backoff, Stopping, Exited, Fatal}
	want := []string{"STOPPED", "STARTING", "RUNNING", "BACKOFF", "STOPPING", "EXITED", "FATAL"}
	for i, state := range states {
		if string(state) != want[i] {
			t.Errorf("state %d = %q, want %q", i, state, want[i])
		}
	}
}

func processDone(p *Process) <-chan struct{} {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	return p.done
}

func waitProcess(t *testing.T, p *Process) {
	t.Helper()
	done := processDone(p)
	if done == nil {
		t.Fatalf("%s : done est nil, Start() n'a pas réussi ?", p.Name)
	}
	waitForDone(t, done)
}

func readLines(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("lecture de %s : %v", path, err)
	}
	s := strings.TrimSpace(string(b))
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// 7.1 : deux instances, même fichier, aucune ligne perdue.
func TestProgramSharedLogfileNoOverwrite(t *testing.T) {
	out := filepath.Join(t.TempDir(), "shared.log")
	cfg := testConfig(`/bin/sh -c "echo instance-$$"`)
	cfg.NumProcs = 2
	cfg.StdoutLogfile = out

	program := newProgram("writer", cfg)
	if err := program.Start(); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	for _, p := range program.Processes {
		waitProcess(t, p)
	}

	lines := readLines(t, out)
	if len(lines) != 2 {
		t.Fatalf("%d lignes, attendu 2 : %q", len(lines), lines)
	}
	if lines[0] == lines[1] {
		t.Errorf("lignes identiques, une instance a écrasé l'autre : %q", lines)
	}
}

// 7.2 : beaucoup d'écritures concurrentes, 100 lignes par instance.
func TestProgramSharedLogfileManyWrites(t *testing.T) {
	out := filepath.Join(t.TempDir(), "shared.log")
	cfg := testConfig(`/bin/sh -c "i=0; while [ $i -lt 100 ]; do echo line-$$-$i; i=$((i+1)); done"`)
	cfg.NumProcs = 2
	cfg.StdoutLogfile = out

	program := newProgram("writer", cfg)
	if err := program.Start(); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	for _, p := range program.Processes {
		waitProcess(t, p)
	}

	lines := readLines(t, out)
	if len(lines) != 200 {
		t.Fatalf("%d lignes, attendu 200", len(lines))
	}
	perPID := map[string]int{}
	for _, l := range lines {
		parts := strings.Split(l, "-")
		if len(parts) != 3 || parts[0] != "line" {
			t.Fatalf("ligne corrompue : %q", l)
		}
		perPID[parts[1]]++
	}
	if len(perPID) != 2 {
		t.Fatalf("%d instances ont écrit, attendu 2 : %v", len(perPID), perPID)
	}
	for pid, n := range perPID {
		if n != 100 {
			t.Errorf("instance %s : %d lignes, attendu 100", pid, n)
		}
	}
}

// 7.3 : un fichier déjà existant n'est pas écrasé.
func TestProgramLogfileKeepsExistingContent(t *testing.T) {
	out := filepath.Join(t.TempDir(), "shared.log")
	if err := os.WriteFile(out, []byte("existing\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig(`/bin/sh -c "echo new"`)
	cfg.NumProcs = 2
	cfg.StdoutLogfile = out

	program := newProgram("writer", cfg)
	if err := program.Start(); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	for _, p := range program.Processes {
		waitProcess(t, p)
	}

	lines := readLines(t, out)
	if len(lines) != 3 || lines[0] != "existing" {
		t.Errorf("contenu = %q, attendu existing + 2 lignes new", lines)
	}
}

// watchCmd sur un lancement courant (ton test actuel ne couvre que le watcher périmé).
func TestWatchCmdUpdatesState(t *testing.T) {
	cmd, err := launchCmd(testConfig(`/bin/sh -c "exit 7"`))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	p := &Process{Name: "w", state: Running, cmd: cmd, pid: cmd.Process.Pid}
	go p.watchCmd(cmd, done)
	waitForDone(t, done)

	if s := p.Status(); s.State != Exited || s.PID != 0 {
		t.Errorf("statut = %+v, attendu EXITED / PID 0", s)
	}
	p.mutex.Lock()
	code := p.exitCode
	p.mutex.Unlock()
	if code != 7 {
		t.Errorf("exitCode = %d, attendu 7", code)
	}
}

func waitManager(t *testing.T, m Manager) {
	t.Helper()
	for _, prog := range m.(*manager).programs {
		for _, p := range prog.Processes {
			if done := processDone(p); done != nil { // ignore les process jamais lancés
				waitForDone(t, done)
			}
		}
	}
}

// Codes de sortie via Process.Start (le critère de l'étape 1).
func TestProcessExitCodes(t *testing.T) {
	for _, tt := range []struct {
		cmd  string
		want int
	}{{"/bin/true", 0}, {"/bin/false", 1}, {`/bin/sh -c "exit 42"`, 42}} {
		t.Run(tt.cmd, func(t *testing.T) {
			p := &Process{Name: "p", Cfg: testConfig(tt.cmd), state: Stopped}
			if err := p.Start(); err != nil {
				t.Fatal(err)
			}
			waitProcess(t, p)
			p.mutex.Lock()
			defer p.mutex.Unlock()
			if p.exitCode != tt.want {
				t.Errorf("exitCode = %d, attendu %d", p.exitCode, tt.want)
			}
		})
	}
}

// Process tué par signal : exitCode -1 selon ton waitCmd.
func TestProcessKilledBySignal(t *testing.T) {
	p := &Process{Name: "p", Cfg: testConfig("/bin/sleep 10"), state: Stopped}
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(p.Status().PID, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	waitProcess(t, p)
	p.mutex.Lock()
	defer p.mutex.Unlock()
	if p.exitCode != -1 {
		t.Errorf("exitCode = %d, attendu -1", p.exitCode)
	}
}

// done fermé => l'état est déjà à jour (ordre garanti par les defer de watchCmd).
func TestProcessDoneClosedAfterStateUpdate(t *testing.T) {
	p := &Process{Name: "p", Cfg: testConfig(`/bin/sh -c "exit 5"`), state: Stopped}
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	waitProcess(t, p)
	if s := p.Status().State; s != Exited {
		t.Errorf("State = %s, attendu EXITED dès que done est fermé", s)
	}
}

// Test de fin d'étape 6 : deux programmes indépendants.
func TestManagerProcessesAreIndependent(t *testing.T) {
	slow, fast := testConfig("/bin/sleep 5"), testConfig("/bin/sleep 1")
	slow.Name, fast.Name = "slow", "fast"
	m, err := New([]config.ProgramConfig{slow, fast})
	if err != nil {
		t.Fatal(err)
	}
	mgr := m.(*manager)
	if err := m.Start([]string{"slow", "fast"}); err != nil {
		t.Fatal(err)
	}
	slowProc := mgr.programs["slow"].Processes[0]
	defer func() {
		syscall.Kill(slowProc.Status().PID, syscall.SIGKILL)
		waitProcess(t, slowProc)
	}()

	start := time.Now()
	waitProcess(t, mgr.programs["fast"].Processes[0])
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("fast terminé après %v, attendu ~1s", elapsed)
	}
	if s := slowProc.Status().State; s != Running {
		t.Errorf("slow = %s, attendu RUNNING", s)
	}
}

// À lancer avec -race.
func TestManagerConcurrentAccess(t *testing.T) {
	a, b := testConfig("/bin/sleep 0.3"), testConfig("/bin/sleep 0.3")
	a.Name, a.NumProcs, b.Name = "a", 2, "b"
	m, err := New([]config.ProgramConfig{a, b})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); m.Start([]string{"a", "b"}) }()
		go func() { defer wg.Done(); m.Status() }()
	}
	wg.Wait()
	waitManager(t, m)
}

func TestManagerGlobal(t *testing.T) {
	nginx := testConfig(`/bin/sh -c "sleep 1; exit 0"`)
	nginx.Name = "nginx"

	vogsphere := testConfig(`/bin/sh -c "sleep 1; exit 3"`)
	vogsphere.Name = "vogsphere"
	vogsphere.NumProcs = 2

	m, err := New([]config.ProgramConfig{nginx, vogsphere})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	// 3 process, noms triés
	statuses := m.Status()
	if len(statuses) != 3 {
		t.Fatalf("%d process, attendu 3", len(statuses))
	}
	names := []string{statuses[0].Name, statuses[1].Name, statuses[2].Name}
	if got, want := strings.Join(names, ","), "nginx,vogsphere_0,vogsphere_1"; got != want {
		t.Fatalf("noms = %q, attendu %q", got, want)
	}
	for _, s := range statuses {
		if s.State != Stopped {
			t.Errorf("%s : %s avant Start, attendu STOPPED", s.Name, s.State)
		}
	}

	// démarrage : 3 PID valides et distincts
	if err := m.Start([]string{"nginx", "vogsphere"}); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	pids := map[int]bool{}
	for _, s := range m.Status() {
		if s.State != Running || s.PID <= 0 {
			t.Errorf("%+v, attendu RUNNING avec PID > 0", s)
		}
		if pids[s.PID] {
			t.Errorf("PID en double : %d", s.PID)
		}
		pids[s.PID] = true
	}

	// fin : codes de sortie et état final
	waitManager(t, m)
	want := map[string]int{"nginx": 0, "vogsphere": 3}
	for progName, prog := range m.(*manager).programs {
		for _, p := range prog.Processes {
			p.mutex.Lock()
			code := p.exitCode
			p.mutex.Unlock()
			if code != want[progName] {
				t.Errorf("%s : exitCode = %d, attendu %d", p.Name, code, want[progName])
			}
		}
	}
	for _, s := range m.Status() {
		if s.State != Exited || s.PID != 0 {
			t.Errorf("%+v, attendu EXITED / PID 0", s)
		}
	}
}