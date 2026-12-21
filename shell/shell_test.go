package shell

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"taskmaster/config"
	"taskmaster/manager"
)

// Lancer depuis la racine du repo :
//   go test ./shell/
//   go test -run Status -v ./shell/
//
// Run() n'est pas teste ici : il depend de readline (terminal, fichier d'historique).
// Les tests appellent directement les commandes de sh.commands, avec sh.out
// redirige vers un buffer.

// ============================ Un faux manager pour les tests ============================

// fakeManager est un manager minimal, controle par chaque test.
// On veut savoir EXACTEMENT ce que le shell recoit, et pouvoir simuler les erreurs.
type fakeManager struct {
	statuses    []manager.ProcessStatus
	statusCalls int              // nombre d'appels a Status()
	calls       []call           // appels recus par Start, Stop et Restart, dans l'ordre
	errs        map[string]error // nom -> erreur a renvoyer pour ce nom
}

type call struct {
	method string
	names  []string
}

var _ manager.Manager = (*fakeManager)(nil)

func (f *fakeManager) Status() []manager.ProcessStatus {
	f.statusCalls++
	return f.statuses
}

// record note l'appel, puis renvoie les erreurs prevues pour ces noms (comme le vrai manager, avec errors.Join).
func (f *fakeManager) record(method string, names []string) error {
	f.calls = append(f.calls, call{method: method, names: slices.Clone(names)})
	var errs []error
	for _, n := range names {
		if err, ok := f.errs[n]; ok {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (f *fakeManager) Start(names []string) error                  { return f.record("Start", names) }
func (f *fakeManager) Stop(names []string) error                   { return f.record("Stop", names) }
func (f *fakeManager) Restart(names []string) error                { return f.record("Restart", names) }
func (f *fakeManager) Reload(configs []config.ProgramConfig) error { return nil }
func (f *fakeManager) Shutdown() error                             { return nil }
func (f *fakeManager) AutoStart() error                            { return nil }
func (f *fakeManager) Programs() []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range f.statuses {
		prog := s.Name
		if i := strings.LastIndex(prog, "_"); i > 0 && isDigits(prog[i+1:]) {
			prog = prog[:i]
		}
		if !seen[prog] {
			seen[prog] = true
			out = append(out, prog)
		}
	}
	slices.Sort(out)
	return out
}

// calledNames renvoie, a plat, tous les noms recus par le manager.
func (f *fakeManager) calledNames() []string {
	var out []string
	for _, c := range f.calls {
		out = append(out, c.names...)
	}
	return out
}

// Les erreurs telles que le vrai manager les renvoie (voir manager/targets.go et manager.go).
func noSuchProcessErr(name string) error { return fmt.Errorf("%w: %q", manager.ErrNoSuchProcess, name) }
func noSuchProgramErr(name string) error { return fmt.Errorf("%w: %q", manager.ErrNoSuchProgram, name) }
func runningErr(name string) error       { return fmt.Errorf("%s: %w", name, manager.ErrAlreadyRunning) }
func stoppedErr(name string) error       { return fmt.Errorf("%s: %w", name, manager.ErrNotRunning) }

func defaultStatuses() []manager.ProcessStatus {
	return []manager.ProcessStatus{
		{Name: "cron", State: manager.Fatal},
		{Name: "nginx", State: manager.Running, PID: 4242, Uptime: time.Hour + 2*time.Minute + 3*time.Second},
		{Name: "worker_0", State: manager.Stopped},
		{Name: "worker_1", State: manager.Stopped},
	}
}

// ============================ Helpers ============================

// newTestShell cree un shell dont la sortie est capturee dans un buffer.
func newTestShell(mgr manager.Manager) (*Shell, *strings.Builder) {
	var out strings.Builder
	sh := New(mgr)
	sh.out = &out
	return sh, &out
}

// runCommand execute une commande de la map, comme le fait Run apres avoir decoupe la ligne.
func runCommand(t *testing.T, sh *Shell, name string, args ...string) error {
	t.Helper()
	cmd, ok := sh.commands[name]
	if !ok {
		t.Fatalf("la commande %q n'existe pas", name)
	}
	return cmd.run(args)
}

// outputLines renvoie les lignes ecrites, sans la derniere ligne vide.
func outputLines(out *strings.Builder) []string {
	s := strings.TrimRight(out.String(), "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// ============================ New ============================

func TestNew_RegistersAllCommands(t *testing.T) {
	sh := New(&fakeManager{})

	want := []string{"exit", "help",  "reload", "restart", "start", "status", "stop"}
	if got := slices.Sorted(maps.Keys(sh.commands)); !slices.Equal(got, want) {
		t.Errorf("commandes = %q, attendu %q", got, want)
	}
	for name, cmd := range sh.commands {
		if strings.TrimSpace(cmd.help) == "" {
			t.Errorf("la commande %q n'a pas de texte d'aide", name)
		}
		if cmd.run == nil {
			t.Errorf("la commande %q n'a pas de fonction run", name)
		}
	}
}

func TestNew_DefaultOutputIsStdout(t *testing.T) {
	if sh := New(&fakeManager{}); sh.out != os.Stdout {
		t.Errorf("sh.out = %v, attendu os.Stdout", sh.out)
	}
}

// ============================ status ============================

func TestStatus_Table(t *testing.T) {
	sh, out := newTestShell(&fakeManager{statuses: defaultStatuses()})

	if err := runCommand(t, sh, "status"); err != nil {
		t.Fatal(err)
	}
	got := outputLines(out)

	if len(got) != 5 {
		t.Fatalf("%d lignes, attendu 5 (en-tete + 4 process) :\n%s", len(got), strings.Join(got, "\n"))
	}
	if f := strings.Fields(got[0]); !slices.Equal(f, []string{"NAME", "STATE", "DESC"}) {
		t.Errorf("en-tete = %q", got[0])
	}

	// Chaque ligne : le nom, puis l'etat, dans l'ordre recu du manager.
	want := []struct{ name, state string }{
		{"cron", "FATAL"},
		{"nginx", "RUNNING"},
		{"worker_0", "STOPPED"},
		{"worker_1", "STOPPED"},
	}
	for i, w := range want {
		f := strings.Fields(got[i+1])
		if len(f) < 2 || f[0] != w.name || f[1] != w.state {
			t.Errorf("ligne %d = %q, attendu %s %s", i+1, got[i+1], w.name, w.state)
		}
	}

	// La colonne STATE commence au meme endroit sur toutes les lignes.
	col := strings.Index(got[0], "STATE")
	for i, w := range want {
		if idx := strings.Index(got[i+1], w.state); idx != col {
			t.Errorf("ligne %q : STATE en colonne %d, attendu %d (colonnes mal alignees)", got[i+1], idx, col)
		}
	}
}

func TestStatus_RunningDescription(t *testing.T) {
	sh, out := newTestShell(&fakeManager{statuses: defaultStatuses()})

	if err := runCommand(t, sh, "status"); err != nil {
		t.Fatal(err)
	}
	for _, line := range outputLines(out)[1:] {
		hasPID := strings.Contains(line, "pid")
		switch {
		case strings.HasPrefix(line, "nginx"):
			if !strings.Contains(line, "pid 4242, uptime 1:02:03") {
				t.Errorf("ligne nginx = %q, attendu \"pid 4242, uptime 1:02:03\"", line)
			}
		case hasPID:
			t.Errorf("seul un process RUNNING doit afficher un pid : %q", line)
		}
	}
}

func TestStatus_NoProcesses(t *testing.T) {
	sh, out := newTestShell(&fakeManager{})

	if err := runCommand(t, sh, "status"); err != nil {
		t.Fatal(err)
	}
	got := outputLines(out)
	if len(got) != 1 || !strings.HasPrefix(got[0], "NAME") {
		t.Errorf("sans process, attendu seulement l'en-tete : %q", got)
	}
}

// status doit redemander l'etat au manager a chaque fois (pas de cache).
func TestStatus_CallsManagerEachTime(t *testing.T) {
	mgr := &fakeManager{statuses: defaultStatuses()}
	sh, _ := newTestShell(mgr)

	for i := 0; i < 3; i++ {
		if err := runCommand(t, sh, "status"); err != nil {
			t.Fatal(err)
		}
	}
	if mgr.statusCalls != 3 {
		t.Errorf("Status() appele %d fois, attendu 3", mgr.statusCalls)
	}
}

// ============================ formatUptime ============================

func TestFormatUptime(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{0, "0:00:00"},
		{5 * time.Second, "0:00:05"},
		{65 * time.Second, "0:01:05"},
		{time.Hour + 2*time.Minute + 3*time.Second, "1:02:03"},
		{59*time.Minute + 59*time.Second, "0:59:59"},
		{25 * time.Hour, "25:00:00"},
		{1900 * time.Millisecond, "0:00:01"}, // les fractions de seconde sont tronquees
	}
	for _, tc := range tests {
		if got := formatUptime(tc.d); got != tc.want {
			t.Errorf("formatUptime(%v) = %q, attendu %q", tc.d, got, tc.want)
		}
	}
}

// ============================ help ============================

func TestHelp_ListsAllCommandsSorted(t *testing.T) {
	sh, out := newTestShell(&fakeManager{})

	if err := runCommand(t, sh, "help"); err != nil {
		t.Fatal(err)
	}
	got := outputLines(out)
	if len(got) < 2 {
		t.Fatalf("help n'affiche rien : %q", got)
	}
	if f := strings.Fields(got[0]); !slices.Equal(f, []string{"NAME", "HELP"}) {
		t.Errorf("en-tete = %q", got[0])
	}

	// Une ligne par commande de la map (sans compter l'en-tete), dans l'ordre alphabetique.
	var names []string
	for _, line := range got[1:] {
		names = append(names, strings.Fields(line)[0])
	}
	want := slices.Sorted(maps.Keys(sh.commands))
	if !slices.Equal(names, want) {
		t.Errorf("commandes listees = %q, attendu %q (toutes, triees)", names, want)
	}

	// Chaque ligne contient le texte d'aide de sa commande, et ces textes sont alignes.
	col := -1
	for _, line := range got[1:] {
		name := strings.Fields(line)[0]
		help := sh.commands[name].help
		idx := strings.Index(line, help)
		if idx < 0 {
			t.Errorf("ligne %q : texte d'aide %q absent", line, help)
			continue
		}
		if col == -1 {
			col = idx
		} else if idx != col {
			t.Errorf("ligne %q : aide en colonne %d, attendu %d (colonnes mal alignees)", line, idx, col)
		}
	}
}

// ============================ exit ============================

func TestExit_ReturnsErrExit(t *testing.T) {
	sh, out := newTestShell(&fakeManager{})

	err := runCommand(t, sh, "exit")
	if !errors.Is(err, errExit) {
		t.Errorf("exit a renvoye %v, attendu errExit", err)
	}
	if out.Len() != 0 {
		t.Errorf("exit ne doit rien afficher : %q", out.String())
	}
}

// ============================ Erreurs d'usage ============================

// status, help et exit n'acceptent aucun argument. Ce n'est pas errExit pour exit.
func TestUsageErrors(t *testing.T) {
	tests := []struct {
		cmd  string
		args []string
		want string
	}{
		{"status", []string{"nginx"}, "usage: status"},
		{"help", []string{"status"}, "usage: help"},
		{"exit", []string{"now"}, "usage: exit"},
	}
	for _, tc := range tests {
		t.Run(tc.cmd, func(t *testing.T) {
			mgr := &fakeManager{statuses: defaultStatuses()}
			sh, out := newTestShell(mgr)

			err := runCommand(t, sh, tc.cmd, tc.args...)
			if err == nil || err.Error() != tc.want {
				t.Errorf("erreur = %v, attendu %q", err, tc.want)
			}
			if errors.Is(err, errExit) {
				t.Error("une erreur d'usage ne doit pas quitter le shell")
			}
			if mgr.statusCalls != 0 {
				t.Error("le manager ne doit pas etre appele quand l'usage est incorrect")
			}
			if out.Len() != 0 {
				t.Errorf("affichage = %q, attendu rien (l'erreur est renvoyee, pas affichee)", out.String())
			}
		})
	}
}

// ============================ resolveNames ============================

func TestResolveNames(t *testing.T) {
	sh := New(&fakeManager{})

	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"un nom", []string{"nginx"}, []string{"nginx"}},
		{"ordre conserve", []string{"web", "worker_0", "api"}, []string{"web", "worker_0", "api"}},
		{"doublons retires, premiere occurrence gardee", []string{"a", "b", "a", "c", "b"}, []string{"a", "b", "c"}},
		{"forme programme:* inchangee", []string{"sleeper:*"}, []string{"sleeper:*"}},
		// Le shell n'expanse plus "all" : c'est le manager qui s'en charge.
		{"all transmis tel quel", []string{"all"}, []string{"all"}},
		{"all et un nom", []string{"nginx", "all"}, []string{"nginx", "all"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := sh.resolveNames("start", tc.args)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("resolveNames(%q) = %q, attendu %q", tc.args, got, tc.want)
			}
		})
	}
}

func TestResolveNames_NoArgs(t *testing.T) {
	sh := New(&fakeManager{})

	for _, cmd := range []string{"start", "stop", "restart"} {
		t.Run(cmd, func(t *testing.T) {
			got, err := sh.resolveNames(cmd, nil)
			if err == nil {
				t.Fatalf("une erreur d'usage etait attendue, obtenu %q", got)
			}
			msg := err.Error()
			if !strings.HasPrefix(msg, "usage: "+cmd+" ") {
				t.Errorf("message = %q, attendu qu'il commence par \"usage: %s \"", msg, cmd)
			}
			for _, form := range []string{"<name>", "<program>:*", "all"} {
				if !strings.Contains(msg, form) {
					t.Errorf("le message d'usage %q ne mentionne pas %q", msg, form)
				}
			}
		})
	}
}

// ============================ start, stop, restart ============================

var controlCommands = []struct {
	cmd, method, okMsg string
}{
	{"start", "Start", "started"},
	{"stop", "Stop", "stopped"},
	{"restart", "Restart", "restarted"},
}

// Chaque commande appelle la bonne methode du manager, et affiche le bon message.
func TestControlCommands_Success(t *testing.T) {
	for _, tc := range controlCommands {
		t.Run(tc.cmd, func(t *testing.T) {
			mgr := &fakeManager{}
			sh, out := newTestShell(mgr)

			if err := runCommand(t, sh, tc.cmd, "napper"); err != nil {
				t.Fatal(err)
			}
			if got, want := outputLines(out), []string{"napper: " + tc.okMsg}; !slices.Equal(got, want) {
				t.Errorf("affichage = %q, attendu %q", got, want)
			}
			if len(mgr.calls) != 1 || mgr.calls[0].method != tc.method {
				t.Errorf("appels au manager = %+v, attendu un seul appel a %s", mgr.calls, tc.method)
			}
		})
	}
}

// Le manager est appele UN NOM A LA FOIS, et les lignes suivent l'ordre tape.
func TestControlCommands_OneNamePerCall(t *testing.T) {
	mgr := &fakeManager{}
	sh, out := newTestShell(mgr)

	if err := runCommand(t, sh, "start", "web", "worker_0", "sleeper:*"); err != nil {
		t.Fatal(err)
	}
	if len(mgr.calls) != 3 {
		t.Fatalf("%d appels au manager, attendu 3 (un par nom) : %+v", len(mgr.calls), mgr.calls)
	}
	for i, want := range []string{"web", "worker_0", "sleeper:*"} {
		if got := mgr.calls[i].names; len(got) != 1 || got[0] != want {
			t.Errorf("appel %d : noms = %q, attendu [%q]", i+1, got, want)
		}
	}
	want := []string{"web: started", "worker_0: started", "sleeper:*: started"}
	if got := outputLines(out); !slices.Equal(got, want) {
		t.Errorf("affichage = %q, attendu %q", got, want)
	}
}

func TestControlCommands_Duplicates(t *testing.T) {
	mgr := &fakeManager{}
	sh, out := newTestShell(mgr)

	if err := runCommand(t, sh, "start", "nginx", "sleeper:*", "nginx", "sleeper:*"); err != nil {
		t.Fatal(err)
	}
	if got := mgr.calledNames(); !slices.Equal(got, []string{"nginx", "sleeper:*"}) {
		t.Errorf("noms recus = %q, attendu [nginx sleeper:*] (sans doublons, dans l'ordre tape)", got)
	}
	if n := len(outputLines(out)); n != 2 {
		t.Errorf("%d lignes affichees, attendu 2", n)
	}
}

// "all" est transmis tel quel au manager (qui l'expanse), sans interroger Status().
func TestControlCommands_AllIsForwarded(t *testing.T) {
	for _, tc := range controlCommands {
		t.Run(tc.cmd, func(t *testing.T) {
			mgr := &fakeManager{statuses: defaultStatuses()}
			sh, out := newTestShell(mgr)

			if err := runCommand(t, sh, tc.cmd, "all"); err != nil {
				t.Fatal(err)
			}
			if got := mgr.calledNames(); !slices.Equal(got, []string{"all"}) {
				t.Errorf("noms recus = %q, attendu [all]", got)
			}
			if mgr.statusCalls != 0 {
				t.Errorf("Status() appele %d fois, attendu 0 (le shell n'expanse plus all)", mgr.statusCalls)
			}
			if got, want := outputLines(out), []string{"all: " + tc.okMsg}; !slices.Equal(got, want) {
				t.Errorf("affichage = %q, attendu %q", got, want)
			}
		})
	}
}

func TestControlCommands_Usage(t *testing.T) {
	for _, tc := range controlCommands {
		t.Run(tc.cmd, func(t *testing.T) {
			mgr := &fakeManager{}
			sh, out := newTestShell(mgr)

			err := runCommand(t, sh, tc.cmd)
			if err == nil || !strings.HasPrefix(err.Error(), "usage: "+tc.cmd+" ") {
				t.Fatalf("erreur = %v, attendu un message qui commence par \"usage: %s \"", err, tc.cmd)
			}
			if len(mgr.calls) != 0 {
				t.Errorf("le manager a ete appele alors qu'il n'y avait aucun nom : %+v", mgr.calls)
			}
			if out.Len() != 0 {
				t.Errorf("affichage = %q, attendu rien", out.String())
			}
		})
	}
}

// ============================ Traduction des erreurs ============================

func TestDescribe(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"deja demarre", runningErr("nginx"), "already started"},
		{"pas demarre", stoppedErr("nginx"), "not running"},
		{"process inconnu", noSuchProcessErr("ghost"), "no such process"},
		{"programme inconnu", noSuchProgramErr("ghost"), "no such program"},
		{"sentinelle seule", manager.ErrNotRunning, "not running"},
		{"emballee deux fois", fmt.Errorf("program: %w", runningErr("nginx")), "already started"},
		{"dans un errors.Join", errors.Join(errors.New("autre"), noSuchProcessErr("ghost")), "no such process"},
		{"erreur inconnue : message brut", errors.New("not implemented"), "not implemented"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := describe(tc.err); got != tc.want {
				t.Errorf("describe(%v) = %q, attendu %q", tc.err, got, tc.want)
			}
		})
	}
}

// Les erreurs du manager s'affichent nom par nom, et les autres noms sont quand meme traites.
func TestControlCommands_ErrorsPerName(t *testing.T) {
	mgr := &fakeManager{errs: map[string]error{
		"nginx":   runningErr("nginx"),
		"ghost":   noSuchProcessErr("ghost"),
		"ghost:*": noSuchProgramErr("ghost"),
	}}
	sh, out := newTestShell(mgr)

	// La commande elle-meme ne renvoie pas d'erreur : elle les affiche.
	if err := runCommand(t, sh, "start", "nginx", "ghost", "ghost:*", "worker_0"); err != nil {
		t.Fatalf("la commande a renvoye %v, attendu nil (les erreurs sont affichees)", err)
	}
	want := []string{
		"nginx: ERROR (already started)",
		"ghost: ERROR (no such process)",
		"ghost:*: ERROR (no such program)",
		"worker_0: started",
	}
	if got := outputLines(out); !slices.Equal(got, want) {
		t.Errorf("affichage :\nobtenu  %q\nattendu %q", got, want)
	}
}

func TestControlCommands_StopNotRunning(t *testing.T) {
	mgr := &fakeManager{errs: map[string]error{"napper": stoppedErr("napper")}}
	sh, out := newTestShell(mgr)

	if err := runCommand(t, sh, "stop", "napper"); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(out.String()); got != "napper: ERROR (not running)" {
		t.Errorf("affichage = %q, attendu \"napper: ERROR (not running)\"", got)
	}
}

// Une erreur que le shell ne connait pas s'affiche telle quelle.
func TestControlCommands_RawError(t *testing.T) {
	mgr := &fakeManager{errs: map[string]error{"web": errors.New("not implemented")}}
	sh, out := newTestShell(mgr)

	if err := runCommand(t, sh, "restart", "web"); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(out.String()); got != "web: ERROR (not implemented)" {
		t.Errorf("affichage = %q, attendu \"web: ERROR (not implemented)\"", got)
	}
}