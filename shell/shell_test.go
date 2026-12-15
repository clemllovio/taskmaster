package shell

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"taskmaster/config"
	"taskmaster/manager"
)

// Lancer depuis la racine du repo :
//   gotestsum --format testname ./shell/
//   gotestsum --format testname -- -run Status ./shell/

const prompt = "taskmaster> "

// ============================ Un faux manager pour les tests ============================

// fakeManager est un manager minimal, contrôlé par chaque test.
// On n'utilise pas le MockManager : ses données (et son uptime) pourraient changer,
// alors qu'ici on veut savoir EXACTEMENT ce que le shell reçoit.
type fakeManager struct {
	statuses    []manager.ProcessStatus
	statusCalls int // nombre d'appels à Status(), pour vérifier qu'une commande a bien (ou pas) été exécutée
}

var _ manager.Manager = (*fakeManager)(nil)

func (f *fakeManager) Status() []manager.ProcessStatus {
	f.statusCalls++
	return f.statuses
}
func (f *fakeManager) Start(names []string) error                  { return nil }
func (f *fakeManager) Stop(names []string) error                   { return nil }
func (f *fakeManager) Restart(names []string) error                { return nil }
func (f *fakeManager) Reload(configs []config.ProgramConfig) error { return nil }
func (f *fakeManager) Shutdown() error                             { return nil }

func defaultStatuses() []manager.ProcessStatus {
	return []manager.ProcessStatus{
		{Name: "cron", State: manager.Fatal},
		{Name: "nginx", State: manager.Running, PID: 4242, Uptime: time.Hour + 2*time.Minute + 3*time.Second},
		{Name: "worker_0", State: manager.Stopped},
		{Name: "worker_1", State: manager.Stopped},
	}
}

// ============================ Helpers ============================

// run "tape" input dans un shell, et renvoie tout ce qu'il a affiché.
func run(t *testing.T, mgr manager.Manager, input string) (string, error) {
	t.Helper()
	var out strings.Builder
	sh := New(mgr, strings.NewReader(input), &out)

	done := make(chan error, 1)
	go func() { done <- sh.Run() }()

	select {
	case err := <-done:
		return out.String(), err
	case <-time.After(2 * time.Second):
		t.Fatalf("Run() ne s'est pas terminé après 2s (boucle infinie ?)\nentrée : %q", input)
		return "", nil
	}
}

// outputs découpe l'affichage complet en morceaux : un par commande.
// Le morceau i contient ce que la commande i a affiché (le prompt sert de séparateur).
func outputs(out string) []string {
	parts := strings.Split(out, prompt)
	return parts[1:] // avant le premier prompt, il n'y a rien
}

// lines découpe un morceau en lignes, sans la dernière ligne vide.
func lines(s string) []string {
	return strings.Split(strings.TrimRight(s, "\n"), "\n")
}

// ============================ Run : la boucle ============================

func TestRun_PromptThenExit(t *testing.T) {
	out, err := run(t, &fakeManager{}, "exit\n")
	if err != nil {
		t.Fatalf("Run() = %v, attendu nil", err)
	}
	if out != prompt {
		t.Errorf("affichage = %q, attendu seulement le prompt %q", out, prompt)
	}
}

// Ctrl+D (fin de l'entrée) : le shell s'arrête proprement, avec un retour à la ligne.
func TestRun_EOF(t *testing.T) {
	out, err := run(t, &fakeManager{}, "")
	if err != nil {
		t.Fatalf("Run() = %v, attendu nil (Ctrl+D n'est pas une erreur)", err)
	}
	if out != prompt+"\n" {
		t.Errorf("affichage = %q, attendu %q", out, prompt+"\n")
	}
}

// Ctrl+D après quelques commandes, sans "exit".
func TestRun_EOFAfterCommands(t *testing.T) {
	mgr := &fakeManager{statuses: defaultStatuses()}
	out, err := run(t, mgr, "status\nhelp\n")
	if err != nil {
		t.Fatalf("Run() = %v, attendu nil", err)
	}
	if mgr.statusCalls != 1 {
		t.Errorf("Status() appelé %d fois, attendu 1", mgr.statusCalls)
	}
	if !strings.HasSuffix(out, prompt+"\n") {
		t.Errorf("l'affichage devrait finir par le prompt suivi d'un retour à la ligne : %q", out)
	}
}

func TestRun_EmptyLines(t *testing.T) {
	mgr := &fakeManager{statuses: defaultStatuses()}
	out, err := run(t, mgr, "\n   \n\t\nexit\n")
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Repeat(prompt, 4); out != want {
		t.Errorf("affichage = %q, attendu 4 prompts et rien d'autre : %q", out, want)
	}
	if mgr.statusCalls != 0 {
		t.Error("une ligne vide ne doit exécuter aucune commande")
	}
}

func TestRun_UnknownCommand(t *testing.T) {
	out, err := run(t, &fakeManager{}, "bonjour\nexit\n")
	if err != nil {
		t.Fatal(err)
	}
	outs := outputs(out)
	if len(outs) != 2 {
		t.Fatalf("%d prompts, attendu 2 (le shell doit continuer après une commande inconnue) : %q", len(outs), out)
	}
	if !strings.Contains(outs[0], `unknown command "bonjour"`) {
		t.Errorf("message = %q, attendu qu'il mentionne la commande inconnue", outs[0])
	}
	if !strings.HasSuffix(outs[0], "\n") {
		t.Errorf("le message doit finir par un retour à la ligne : %q", outs[0])
	}
}

// Une erreur de commande n'arrête pas le shell.
func TestRun_ContinuesAfterError(t *testing.T) {
	mgr := &fakeManager{statuses: defaultStatuses()}
	out, err := run(t, mgr, "status nginx\nstatus\nexit\n")
	if err != nil {
		t.Fatalf("Run() = %v : une erreur de commande ne doit pas arrêter le shell", err)
	}
	outs := outputs(out)
	if len(outs) != 3 {
		t.Fatalf("%d prompts, attendu 3 : %q", len(outs), out)
	}
	if strings.TrimSpace(outs[0]) != "usage: status" {
		t.Errorf("1re commande : %q, attendu \"usage: status\"", outs[0])
	}
	if mgr.statusCalls != 1 {
		t.Errorf("Status() appelé %d fois, attendu 1 (seulement pour le \"status\" valide)", mgr.statusCalls)
	}
}

// Les espaces autour de la commande sont ignorés.
func TestRun_ExtraSpaces(t *testing.T) {
	mgr := &fakeManager{statuses: defaultStatuses()}
	if _, err := run(t, mgr, "   status   \nexit\n"); err != nil {
		t.Fatal(err)
	}
	if mgr.statusCalls != 1 {
		t.Errorf("\"   status   \" n'a pas exécuté status")
	}
}

// Après exit, plus rien n'est exécuté.
func TestRun_StopsAtExit(t *testing.T) {
	mgr := &fakeManager{statuses: defaultStatuses()}
	out, err := run(t, mgr, "exit\nstatus\n")
	if err != nil {
		t.Fatal(err)
	}
	if mgr.statusCalls != 0 {
		t.Error("status a été exécuté après exit")
	}
	if out != prompt {
		t.Errorf("affichage = %q, attendu seulement le prompt", out)
	}
}

func TestRun_ExitWithArgs(t *testing.T) {
	mgr := &fakeManager{statuses: defaultStatuses()}
	out, err := run(t, mgr, "exit now\nexit\n")
	if err != nil {
		t.Fatal(err)
	}
	outs := outputs(out)
	if len(outs) != 2 {
		t.Fatalf("\"exit now\" a quitté le shell au lieu d'afficher une erreur d'usage : %q", out)
	}
	if strings.TrimSpace(outs[0]) != "usage: exit" {
		t.Errorf("message = %q, attendu \"usage: exit\"", outs[0])
	}
}

// Les commandes sont sensibles à la casse, comme dans un vrai shell.
func TestRun_CaseSensitive(t *testing.T) {
	out, err := run(t, &fakeManager{}, "STATUS\nexit\n")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `unknown command "STATUS"`) {
		t.Errorf("\"STATUS\" devrait être une commande inconnue : %q", out)
	}
}

// Une vraie erreur de lecture doit être renvoyée par Run.
type brokenReader struct{}

var errBroken = errors.New("disque en feu")

func (brokenReader) Read(p []byte) (int, error) { return 0, errBroken }

func TestRun_ReadError(t *testing.T) {
	var out strings.Builder
	err := New(&fakeManager{}, brokenReader{}, &out).Run()
	if !errors.Is(err, errBroken) {
		t.Errorf("Run() = %v, attendu l'erreur de lecture", err)
	}
}

// ============================ status ============================

func TestStatus_Table(t *testing.T) {
	out, err := run(t, &fakeManager{statuses: defaultStatuses()}, "status\nexit\n")
	if err != nil {
		t.Fatal(err)
	}
	got := lines(outputs(out)[0])

	if len(got) != 5 {
		t.Fatalf("%d lignes, attendu 5 (en-tête + 4 process) :\n%s", len(got), strings.Join(got, "\n"))
	}
	if f := strings.Fields(got[0]); !slices.Equal(f, []string{"NAME", "STATE", "DESC"}) {
		t.Errorf("en-tête = %q", got[0])
	}

	// Chaque ligne : le nom, puis l'état, dans l'ordre reçu du manager.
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

	// La colonne STATE commence au même endroit sur toutes les lignes.
	col := strings.Index(got[0], "STATE")
	for i, w := range want {
		if idx := strings.Index(got[i+1], w.state); idx != col {
			t.Errorf("ligne %q : STATE en colonne %d, attendu %d (colonnes mal alignées)", got[i+1], idx, col)
		}
	}
}

func TestStatus_RunningDescription(t *testing.T) {
	out, err := run(t, &fakeManager{statuses: defaultStatuses()}, "status\nexit\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range lines(outputs(out)[0])[1:] {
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
	out, err := run(t, &fakeManager{}, "status\nexit\n")
	if err != nil {
		t.Fatal(err)
	}
	got := lines(outputs(out)[0])
	if len(got) != 1 || !strings.HasPrefix(got[0], "NAME") {
		t.Errorf("sans process, attendu seulement l'en-tête : %q", got)
	}
}

// status doit redemander l'état au manager à chaque fois (pas de cache).
func TestStatus_CallsManagerEachTime(t *testing.T) {
	mgr := &fakeManager{statuses: defaultStatuses()}
	if _, err := run(t, mgr, "status\nstatus\nstatus\nexit\n"); err != nil {
		t.Fatal(err)
	}
	if mgr.statusCalls != 3 {
		t.Errorf("Status() appelé %d fois, attendu 3", mgr.statusCalls)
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
		{1900 * time.Millisecond, "0:00:01"}, // les fractions de seconde sont tronquées
	}
	for _, tc := range tests {
		if got := formatUptime(tc.d); got != tc.want {
			t.Errorf("formatUptime(%v) = %q, attendu %q", tc.d, got, tc.want)
		}
	}
}

// ============================ help ============================

func TestHelp_ListsAllCommandsSorted(t *testing.T) {
	out, err := run(t, &fakeManager{}, "help\nexit\n")
	if err != nil {
		t.Fatal(err)
	}
	got := lines(outputs(out)[0])
	if len(got) < 2 {
		t.Fatalf("help n'affiche rien : %q", got)
	}

	// Une ligne par commande de la map (sans compter l'en-tête), dans l'ordre alphabétique.
	sh := New(&fakeManager{}, strings.NewReader(""), &strings.Builder{})
	var names []string
	for _, line := range got[1:] {
		names = append(names, strings.Fields(line)[0])
	}
	want := slices.Sorted(maps.Keys(sh.commands))
	if !slices.Equal(names, want) {
		t.Errorf("commandes listées = %q, attendu %q (toutes, triées)", names, want)
	}

	// Chaque ligne contient le texte d'aide de sa commande.
	for _, line := range got[1:] {
		name := strings.Fields(line)[0]
		if help := sh.commands[name].help; !strings.Contains(line, help) {
			t.Errorf("ligne %q : texte d'aide %q absent", line, help)
		}
	}

	// Les textes d'aide sont alignés.
	col := -1
	for _, line := range got[1:] {
		name := strings.Fields(line)[0]
		idx := strings.Index(line, sh.commands[name].help)
		if col == -1 {
			col = idx
		} else if idx != col {
			t.Errorf("ligne %q : aide en colonne %d, attendu %d (colonnes mal alignées)", line, idx, col)
		}
	}
}

func TestHelp_EveryCommandHasHelp(t *testing.T) {
	sh := New(&fakeManager{}, strings.NewReader(""), &strings.Builder{})
	for name, cmd := range sh.commands {
		if strings.TrimSpace(cmd.help) == "" {
			t.Errorf("la commande %q n'a pas de texte d'aide", name)
		}
		if cmd.run == nil {
			t.Errorf("la commande %q n'a pas de fonction run", name)
		}
	}
}

// ============================ Erreurs d'usage ============================

func TestUsageErrors(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"status nginx", "usage: status"},
		{"help status", "usage: help"},
		{"exit now", "usage: exit"},
	}
	for _, tc := range tests {
		t.Run(tc.input, func(t *testing.T) {
			mgr := &fakeManager{statuses: defaultStatuses()}
			out, err := run(t, mgr, tc.input+"\nexit\n")
			if err != nil {
				t.Fatal(err)
			}
			outs := outputs(out)
			if len(outs) < 1 || strings.TrimSpace(outs[0]) != tc.want {
				t.Errorf("affichage = %q, attendu %q", out, tc.want)
			}
		})
	}
}