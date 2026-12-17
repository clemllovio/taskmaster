package config

import (
	"slices"
	"testing"
)

// Lancer : gotestsum --format testname -- -run Diff ./config/

func prog(name, cmd string, numprocs int) ProgramConfig {
	return ProgramConfig{
		Name: name, Cmd: cmd, NumProcs: numprocs, Umask: -1, AutoStart: true,
		AutoRestart: RestartUnexpected, ExitCodes: []int{0}, StartSecs: 1, StartRetries: 3,
		StopSignal: SigTerm, StopWaitSecs: 10,
	}
}

func namesOf(cfgs []ProgramConfig) []string {
	out := []string{}
	for _, c := range cfgs {
		out = append(out, c.Name)
	}
	return out
}

// orEmpty permet de comparer une liste nil avec une liste vide.
func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func checkDiff(t *testing.T, d Diff, added, removed, changed, unchanged []string) {
	t.Helper()
	check := func(label string, got, want []string) {
		t.Helper()
		if !slices.Equal(orEmpty(got), orEmpty(want)) {
			t.Errorf("%s = %q, attendu %q", label, got, want)
		}
	}
	check("Added", namesOf(d.Added), added)
	check("Removed", d.Removed, removed)
	check("Changed", namesOf(d.Changed), changed)
	check("Unchanged", d.Unchanged, unchanged)
}

// L'exemple de la leçon : un de chaque.
func TestDiff_Example(t *testing.T) {
	oldCfgs := []ProgramConfig{prog("nginx", "nginx", 1), prog("worker", "work", 2), prog("cron", "cron", 1)}
	newCfgs := []ProgramConfig{prog("backup", "backup", 1), prog("nginx", "nginx", 1), prog("worker", "work", 4)}

	d := ComputeDiff(oldCfgs, newCfgs)
	checkDiff(t, d, []string{"backup"}, []string{"cron"}, []string{"worker"}, []string{"nginx"})
}

// Added et Changed doivent contenir les NOUVELLES configs complètes.
func TestDiff_KeepsNewConfigs(t *testing.T) {
	oldCfgs := []ProgramConfig{prog("worker", "work", 2)}
	newCfgs := []ProgramConfig{prog("backup", "backup.sh", 1), prog("worker", "work", 4)}

	d := ComputeDiff(oldCfgs, newCfgs)
	if len(d.Added) != 1 || !d.Added[0].Equal(newCfgs[0]) {
		t.Errorf("Added = %+v\nattendu la nouvelle config complète de backup", d.Added)
	}
	if len(d.Changed) != 1 || d.Changed[0].NumProcs != 4 {
		t.Errorf("Changed = %+v\nattendu la NOUVELLE config de worker (numprocs 4)", d.Changed)
	}
}

func TestDiff_Identical(t *testing.T) {
	cfgs := []ProgramConfig{prog("a", "x", 1), prog("b", "y", 1)}
	d := ComputeDiff(cfgs, []ProgramConfig{prog("a", "x", 1), prog("b", "y", 1)})
	checkDiff(t, d, nil, nil, nil, []string{"a", "b"})
}

// Premier chargement : rien avant, tout est nouveau.
func TestDiff_FromEmpty(t *testing.T) {
	d := ComputeDiff(nil, []ProgramConfig{prog("a", "x", 1), prog("b", "y", 1)})
	checkDiff(t, d, []string{"a", "b"}, nil, nil, nil)
}

// Tout a disparu.
func TestDiff_ToEmpty(t *testing.T) {
	d := ComputeDiff([]ProgramConfig{prog("a", "x", 1), prog("b", "y", 1)}, nil)
	checkDiff(t, d, nil, []string{"a", "b"}, nil, nil)
}

// Un renommage = une suppression + un ajout.
func TestDiff_Rename(t *testing.T) {
	d := ComputeDiff([]ProgramConfig{prog("old", "x", 1)}, []ProgramConfig{prog("new", "x", 1)})
	checkDiff(t, d, []string{"new"}, []string{"old"}, nil, nil)
}

// N'importe quel champ modifié rend le programme "Changed".
func TestDiff_AnyFieldChange(t *testing.T) {
	base := prog("web", "x", 1)
	mods := map[string]func(c *ProgramConfig){
		"cmd":       func(c *ProgramConfig) { c.Cmd = "y" },
		"env":       func(c *ProgramConfig) { c.Env = map[string]string{"A": "1"} },
		"exitcodes": func(c *ProgramConfig) { c.ExitCodes = []int{0, 2} },
		"umask":     func(c *ProgramConfig) { c.Umask = 0o022 },
	}
	for name, mod := range mods {
		t.Run(name, func(t *testing.T) {
			changed := base
			changed.ExitCodes = slices.Clone(base.ExitCodes)
			mod(&changed)
			d := ComputeDiff([]ProgramConfig{base}, []ProgramConfig{changed})
			checkDiff(t, d, nil, nil, []string{"web"}, nil)
		})
	}
}

// Les quatre listes sont triées par nom, même si les entrées ne le sont pas.
func TestDiff_Sorted(t *testing.T) {
	oldCfgs := []ProgramConfig{
		prog("zz_removed", "x", 1), prog("mm_same", "x", 1), prog("yy_changed", "x", 1),
		prog("aa_removed", "x", 1), prog("bb_changed", "x", 1), prog("cc_same", "x", 1),
	}
	newCfgs := []ProgramConfig{
		prog("yy_changed", "y", 1), prog("zz_added", "x", 1), prog("mm_same", "x", 1),
		prog("bb_changed", "y", 1), prog("cc_same", "x", 1), prog("aa_added", "x", 1),
	}
	d := ComputeDiff(oldCfgs, newCfgs)
	checkDiff(t, d,
		[]string{"aa_added", "zz_added"},
		[]string{"aa_removed", "zz_removed"},
		[]string{"bb_changed", "yy_changed"},
		[]string{"cc_same", "mm_same"},
	)
}

// Le résultat ne doit pas dépendre de l'ordre (aléatoire) des maps : 50 appels, 50 résultats identiques.
func TestDiff_Deterministic(t *testing.T) {
	oldCfgs := []ProgramConfig{prog("c", "x", 1), prog("a", "x", 1), prog("e", "x", 1), prog("g", "x", 1)}
	newCfgs := []ProgramConfig{prog("b", "x", 1), prog("a", "y", 1), prog("g", "x", 1), prog("d", "x", 1)}
	first := ComputeDiff(oldCfgs, newCfgs)
	for i := 0; i < 50; i++ {
		d := ComputeDiff(oldCfgs, newCfgs)
		checkDiff(t, d, namesOf(first.Added), first.Removed, namesOf(first.Changed), first.Unchanged)
		if t.Failed() {
			return
		}
	}
}

// ComputeDiff ne doit pas modifier les slices qu'on lui donne (ni leur ordre).
func TestDiff_DoesNotModifyInputs(t *testing.T) {
	oldCfgs := []ProgramConfig{prog("z", "x", 1), prog("a", "x", 1)}
	newCfgs := []ProgramConfig{prog("y", "x", 1), prog("b", "x", 1)}

	ComputeDiff(oldCfgs, newCfgs)

	if got := namesOf(oldCfgs); !slices.Equal(got, []string{"z", "a"}) {
		t.Errorf("l'ordre de oldCfgs a été modifié : %q (tri sur place ?)", got)
	}
	if got := namesOf(newCfgs); !slices.Equal(got, []string{"y", "b"}) {
		t.Errorf("l'ordre de newCfgs a été modifié : %q (tri sur place ?)", got)
	}
}

func TestDiff_BothEmpty(t *testing.T) {
	checkDiff(t, ComputeDiff(nil, nil), nil, nil, nil, nil)
}