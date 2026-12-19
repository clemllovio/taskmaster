package shell

import (
	"slices"
	"testing"

	"taskmaster/manager"
)

// Ces tests utilisent fakeManager et defaultStatuses, definis dans shell_test.go.

// ============================ splitLine ============================

func TestSplitLine(t *testing.T) {
	tests := []struct {
		name    string
		line    string
		pos     int
		done    []string
		current string
	}{
		{"ligne vide", "", 0, nil, ""},
		{"debut de commande", "st", 2, nil, "st"},
		{"commande complete", "status", 6, nil, "status"},
		{"espace apres la commande", "start ", 6, []string{"start"}, ""},
		{"debut d'argument", "start ng", 8, []string{"start"}, "ng"},
		{"espace apres un argument", "start nginx ", 12, []string{"start", "nginx"}, ""},
		{"deuxieme argument", "start nginx sl", 14, []string{"start", "nginx"}, "sl"},
		{"espaces autour", "  start  ", 9, []string{"start"}, ""},
		{"tabulation apres la commande", "start\t", 6, []string{"start"}, ""},
		{"curseur au milieu de la ligne", "start nginx", 3, nil, "sta"},
		{"curseur au debut", "start", 0, nil, ""},
		{"curseur apres la fin", "st", 10, nil, "st"},
		{"caracteres non ASCII", "start é", 7, []string{"start"}, "é"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			done, cur := splitLine([]rune(tc.line), tc.pos)
			if !slices.Equal(done, tc.done) || cur != tc.current {
				t.Errorf("splitLine(%q, %d) = %v, %q ; attendu %v, %q",
					tc.line, tc.pos, done, cur, tc.done, tc.current)
			}
		})
	}
}

// ============================ completerCandidates ============================

func TestCompleterCandidates(t *testing.T) {
	// Volontairement desordonnes : le resultat doit etre trie.
	commands := []string{"status", "help", "exit", "start", "stop", "restart"}
	names := []string{"all", "nginx", "worker_1", "worker:*", "worker_0"}

	tests := []struct {
		name    string
		done    []string
		current string
		want    []string
	}{
		// Premier mot : les commandes.
		{"toutes les commandes", nil, "", []string{"exit", "help", "restart", "start", "status", "stop"}},
		{"prefixe s", nil, "s", []string{"start", "status", "stop"}},
		{"prefixe st", nil, "st", []string{"start", "status", "stop"}},
		{"une seule commande", nil, "he", []string{"help"}},
		{"aucune commande", nil, "zz", nil},

		// Arguments des commandes qui prennent des noms.
		{"start : tous les noms", []string{"start"}, "", []string{"all", "nginx", "worker:*", "worker_0", "worker_1"}},
		{"stop : prefixe", []string{"stop"}, "n", []string{"nginx"}},
		{"restart : tous les noms", []string{"restart"}, "", []string{"all", "nginx", "worker:*", "worker_0", "worker_1"}},
		{"prefixe worker", []string{"start"}, "w", []string{"worker:*", "worker_0", "worker_1"}},
		{"all propose en premier argument", []string{"start"}, "a", []string{"all"}},

		// Ce qui est deja tape n'est pas repropose.
		{"nom deja saisi exclu", []string{"start", "nginx"}, "", []string{"worker:*", "worker_0", "worker_1"}},
		{"all n'est plus propose apres un nom", []string{"start", "nginx"}, "a", nil},
		{"un seul process restant", []string{"start", "worker_0"}, "worker_", []string{"worker_1"}},
		{"plus rien apres all", []string{"start", "all"}, "", nil},

		// Les autres commandes ne completent aucun nom.
		{"status sans argument", []string{"status"}, "", nil},
		{"help sans argument", []string{"help"}, "", nil},
		{"exit sans argument", []string{"exit"}, "", nil},
		{"commande inconnue", []string{"bogus"}, "", nil},
		{"aucun nom ne correspond", []string{"start"}, "zz", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := completerCandidates(tc.done, tc.current, commands, names)
			if !slices.Equal(got, tc.want) {
				t.Errorf("completerCandidates(%v, %q) = %q, attendu %q", tc.done, tc.current, got, tc.want)
			}
		})
	}
}

// ============================ getNamesCompleter ============================

func TestGetNamesCompleter(t *testing.T) {
	mgr := &fakeManager{statuses: defaultStatuses()}
	sh := New(mgr)

	got := sh.getNamesCompleter("")
	slices.Sort(got)

	// all, chaque process, et un "programme:*" par groupe (worker_0 et worker_1 -> worker:*, une seule fois).
	want := []string{"all", "cron", "nginx", "worker:*", "worker_0", "worker_1"}
	if !slices.Equal(got, want) {
		t.Errorf("noms = %q, attendu %q", got, want)
	}
	if mgr.statusCalls != 1 {
		t.Errorf("Status() appele %d fois, attendu 1", mgr.statusCalls)
	}
}

func TestGetNamesCompleterWithoutProcesses(t *testing.T) {
	sh := New(&fakeManager{})

	if got := sh.getNamesCompleter(""); !slices.Equal(got, []string{"all"}) {
		t.Errorf("noms = %q, attendu [all]", got)
	}
}

func TestGetNamesCompleterSeveralGroups(t *testing.T) {
	sh := New(&fakeManager{statuses: []manager.ProcessStatus{
		{Name: "api_0"}, {Name: "api_1"}, {Name: "worker_0"}, {Name: "worker_1"}, {Name: "worker_2"},
	}})

	got := sh.getNamesCompleter("")
	slices.Sort(got)

	want := []string{"all", "api:*", "api_0", "api_1", "worker:*", "worker_0", "worker_1", "worker_2"}
	if !slices.Equal(got, want) {
		t.Errorf("noms = %q, attendu %q", got, want)
	}
}

// ============================ Completer.Do ============================

// complete tape `line` avec le curseur a la fin, et renvoie ce que readline recevrait
// (les suffixes a ajouter, et le nombre de caracteres deja tapes).
func complete(sh *Shell, line string) ([]string, int) {
	runes := []rune(line)
	got, n := (&Completer{s: sh}).Do(runes, len(runes))

	var out []string
	for _, r := range got {
		out = append(out, string(r))
	}
	return out, n
}

func TestCompleterDo(t *testing.T) {
	sh := New(&fakeManager{statuses: defaultStatuses()})

	tests := []struct {
		name       string
		line       string
		want       []string
		wantLength int
	}{
		{"debut de commande", "sta", []string{"rt ", "tus "}, 3},
		{"commande unique", "he", []string{"lp "}, 2},
		{"toutes les commandes", "", []string{"exit ", "help ", "reload ", "restart ", "start ", "status ", "stop "}, 0},
		{"debut d'un nom", "start ng", []string{"inx "}, 2},
		{"tous les noms", "start ", []string{"all ", "cron ", "nginx ", "worker:* ", "worker_0 ", "worker_1 "}, 0},
		{"prefixe commun", "stop worker_", []string{"0 ", "1 "}, 7},
		{"nom deja saisi exclu", "start nginx ", []string{"cron ", "worker:* ", "worker_0 ", "worker_1 "}, 0},
		{"commande sans noms", "status ", nil, 0},
		{"aucune correspondance", "zz", nil, 0},
		{"aucun nom correspondant", "start zz", nil, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, n := complete(sh, tc.line)
			if !slices.Equal(got, tc.want) || n != tc.wantLength {
				t.Errorf("Do(%q) = %q, %d ; attendu %q, %d", tc.line, got, n, tc.want, tc.wantLength)
			}
		})
	}
}

// Le curseur n'est pas toujours en fin de ligne : on complete ce qui est avant lui.
func TestCompleterDoCursorInMiddle(t *testing.T) {
	sh := New(&fakeManager{statuses: defaultStatuses()})
	c := &Completer{s: sh}

	got, n := c.Do([]rune("start ng"), 3)
	var out []string
	for _, r := range got {
		out = append(out, string(r))
	}
	if want := []string{"rt ", "tus "}; !slices.Equal(out, want) || n != 3 {
		t.Errorf("Do(\"start ng\", 3) = %q, %d ; attendu %q, 3", out, n, want)
	}
}

// Un curseur apres la fin de la ligne ne doit pas faire paniquer.
func TestCompleterDoCursorBeyondEnd(t *testing.T) {
	sh := New(&fakeManager{statuses: defaultStatuses()})
	c := &Completer{s: sh}

	got, n := c.Do([]rune("sta"), 99)
	if len(got) != 2 || n != 3 {
		t.Errorf("Do(\"sta\", 99) = %q, %d ; attendu 2 suffixes et une longueur de 3", got, n)
	}
}