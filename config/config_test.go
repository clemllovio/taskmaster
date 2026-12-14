package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// Lancer depuis la racine du repo :
//   go test ./config/          (résumé)
//   go test -v ./config/       (détail de chaque test)
//   go test -run Validate ./config/   (seulement les tests dont le nom contient "Validate")

// ============================ Helpers ============================

// ptr renvoie un pointeur vers une copie de v : on ne peut pas écrire &1 ou &"abc" en Go.
func ptr[T any](v T) *T { return &v }

// validConfig renvoie une config complète et valide. Chaque test la modifie
// pour casser UNE seule règle à la fois.
func validConfig() ProgramConfig {
	return ProgramConfig{
		Name:         "web",
		Cmd:          "sleep 1",
		NumProcs:     1,
		Umask:        -1,
		AutoStart:    true,
		AutoRestart:  "unexpected",
		ExitCodes:    []int{0},
		StartSecs:    1,
		StartRetries: 3,
		StopSignal:   "TERM",
		StopWaitSecs: 10,
	}
}

// validationErrors extrait toutes les *ValidationError contenues dans err,
// même quand elles sont regroupées par errors.Join ou emballées avec %w.
// (Pas besoin de comprendre le détail : errors.Join produit une erreur qui
// possède une méthode Unwrap() []error, et %w une méthode Unwrap() error.)
func validationErrors(err error) []*ValidationError {
	var out []*ValidationError
	var walk func(error)
	walk = func(e error) {
		if e == nil {
			return
		}
		if ve, ok := e.(*ValidationError); ok {
			out = append(out, ve)
			return
		}
		switch u := e.(type) {
		case interface{ Unwrap() []error }:
			for _, inner := range u.Unwrap() {
				walk(inner)
			}
		case interface{ Unwrap() error }:
			walk(u.Unwrap())
		}
	}
	walk(err)
	return out
}

// fieldsOf renvoie, triés, les champs fautifs signalés dans err.
func fieldsOf(err error) []string {
	var fields []string
	for _, ve := range validationErrors(err) {
		fields = append(fields, ve.Field)
	}
	slices.Sort(fields)
	return fields
}

// normalizeEnv : pour nous, une map vide et une map nil veulent dire la même
// chose ("pas de variables"), mais reflect.DeepEqual les considère différentes.
func normalizeEnv(c *ProgramConfig) {
	if len(c.Env) == 0 {
		c.Env = nil
	}
}

// fieldValue affiche la valeur d'un champ à partir de son nom YAML,
// pour rendre les messages d'échec lisibles.
func fieldValue(c ProgramConfig, field string) string {
	switch field {
	case "cmd":
		return fmt.Sprintf("cmd = %q", c.Cmd)
	case "numprocs":
		return fmt.Sprintf("numprocs = %d", c.NumProcs)
	case "umask":
		return fmt.Sprintf("umask = %d (en octal : %04o)", c.Umask, c.Umask)
	case "autorestart":
		return fmt.Sprintf("autorestart = %q", c.AutoRestart)
	case "exitcodes":
		return fmt.Sprintf("exitcodes = %v (nil : %t)", c.ExitCodes, c.ExitCodes == nil)
	case "startsecs":
		return fmt.Sprintf("startsecs = %d", c.StartSecs)
	case "startretries":
		return fmt.Sprintf("startretries = %d", c.StartRetries)
	case "stopsignal":
		return fmt.Sprintf("stopsignal = %q", c.StopSignal)
	case "stopwaitsecs":
		return fmt.Sprintf("stopwaitsecs = %d", c.StopWaitSecs)
	}
	return "?"
}

// writeFile crée un fichier temporaire (supprimé automatiquement à la fin du test).
func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "taskmaster.yaml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func names(cfgs []ProgramConfig) []string {
	var out []string
	for _, c := range cfgs {
		out = append(out, c.Name)
	}
	return out
}

// ============================ toConfig ============================

// Seul cmd est fourni : tout le reste doit prendre sa valeur par défaut.
func TestToConfig_Defaults(t *testing.T) {
	got := rawProgram{Cmd: ptr("sleep 1")}.toConfig("web")
	normalizeEnv(&got)

	if want := validConfig(); !reflect.DeepEqual(got, want) {
		t.Errorf("\nobtenu  %+v\nattendu %+v", got, want)
	}
}

// Tous les champs fournis, dont des zero values (0, false) :
// ils doivent écraser les défauts. C'est tout l'intérêt des pointeurs.
func TestToConfig_Overrides(t *testing.T) {
	raw := rawProgram{
		Cmd:           ptr("nginx -g 'daemon off;'"),
		NumProcs:      ptr(3),
		Umask:         ptr(0),
		WorkingDir:    ptr("/tmp"),
		AutoStart:     ptr(false),
		AutoRestart:   ptr(RestartNever),
		ExitCodes:     []int{0, 2},
		StartSecs:     ptr(0),
		StartRetries:  ptr(0),
		StopSignal:    ptr(SigInt),
		StopWaitSecs:  ptr(5),
		StdoutLogfile: ptr("/tmp/out.log"),
		StderrLogfile: ptr("/tmp/err.log"),
		Env:           map[string]string{"A": "1"},
	}
	got := raw.toConfig("nginx")
	want := ProgramConfig{
		Name:          "nginx",
		Cmd:           "nginx -g 'daemon off;'",
		NumProcs:      3,
		Umask:         0,
		WorkingDir:    "/tmp",
		AutoStart:     false,
		AutoRestart:   "never",
		ExitCodes:     []int{0, 2},
		StartSecs:     0,
		StartRetries:  0,
		StopSignal:    "INT",
		StopWaitSecs:  5,
		StdoutLogfile: "/tmp/out.log",
		StderrLogfile: "/tmp/err.log",
		Env:           map[string]string{"A": "1"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("\nobtenu  %+v\nattendu %+v", got, want)
	}
}

// Le nom vient du paramètre, pas du contenu.
func TestToConfig_Name(t *testing.T) {
	if got := (rawProgram{}).toConfig("vogsphere").Name; got != "vogsphere" {
		t.Errorf("Name = %q, attendu %q", got, "vogsphere")
	}
}

// Deux configs créées avec les défauts ne doivent pas partager la même slice
// ExitCodes : modifier l'une ne doit pas modifier l'autre (piège de la leçon 2).
func TestToConfig_DefaultsNotShared(t *testing.T) {
	a := rawProgram{Cmd: ptr("true")}.toConfig("a")
	b := rawProgram{Cmd: ptr("true")}.toConfig("b")

	a.ExitCodes[0] = 99
	if b.ExitCodes[0] != 0 {
		t.Errorf("b.ExitCodes = %v : la slice par défaut est partagée entre les configs", b.ExitCodes)
	}
}

// ============================ ValidationError ============================

func TestValidationError_Message(t *testing.T) {
	err := &ValidationError{Program: "nginx", Field: "numprocs", Reason: "must be >= 1"}
	want := `program "nginx": numprocs: must be >= 1`
	if got := err.Error(); got != want {
		t.Errorf("Error() = %q, attendu %q", got, want)
	}
}

// ============================ Validate : configs valides ============================

func TestValidate_ValidConfig(t *testing.T) {
	// Vérifie aussi le piège du nil typé (leçon 4) : il faut un vrai nil.
	if err := validConfig().Validate(); err != nil {
		t.Fatalf("config valide refusée : %v", err)
	}
}

func TestValidate_ValidEdgeCases(t *testing.T) {
	tests := []struct {
		name string
		mod  func(c *ProgramConfig)
	}{
		{"umask -1 (non défini)", func(c *ProgramConfig) { c.Umask = -1 }},
		{"umask 000", func(c *ProgramConfig) { c.Umask = 0 }},
		{"umask 022", func(c *ProgramConfig) { c.Umask = 0o022 }},
		{"umask 777", func(c *ProgramConfig) { c.Umask = 0o777 }},
		{"numprocs 10", func(c *ProgramConfig) { c.NumProcs = 10 }},
		{"startsecs 0", func(c *ProgramConfig) { c.StartSecs = 0 }},
		{"startretries 0", func(c *ProgramConfig) { c.StartRetries = 0 }},
		{"stopwaitsecs 1", func(c *ProgramConfig) { c.StopWaitSecs = 1 }},
		{"exitcodes 0 et 255", func(c *ProgramConfig) { c.ExitCodes = []int{0, 255} }},
		{"plusieurs exitcodes", func(c *ProgramConfig) { c.ExitCodes = []int{0, 1, 2, 42} }},
		{"autorestart always", func(c *ProgramConfig) { c.AutoRestart = "always" }},
		{"autorestart never", func(c *ProgramConfig) { c.AutoRestart = "never" }},
		{"autorestart unexpected", func(c *ProgramConfig) { c.AutoRestart = "unexpected" }},
		{"cmd entourée d'espaces", func(c *ProgramConfig) { c.Cmd = "  sleep 1  " }},
		{"autostart false", func(c *ProgramConfig) { c.AutoStart = false }},
		{"workingdir et logs", func(c *ProgramConfig) {
			c.WorkingDir = "/tmp"
			c.StdoutLogfile = "/tmp/out.log"
			c.StderrLogfile = "/tmp/err.log"
		}},
		{"env", func(c *ProgramConfig) { c.Env = map[string]string{"A": "1", "B": ""} }},
	}
	for _, sig := range []StopSignal{SigTerm, SigInt, SigQuit, SigKill, SigUsr1, SigUsr2, SigHup} {
		tests = append(tests, struct {
			name string
			mod  func(c *ProgramConfig)
		}{"stopsignal " + string(sig), func(c *ProgramConfig) { c.StopSignal = sig }})
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := validConfig()
			tc.mod(&c)
			if err := c.Validate(); err != nil {
				t.Errorf("config valide refusée : %v", err)
			}
		})
	}
}

// ============================ Validate : une règle cassée à la fois ============================

func TestValidate_Rules(t *testing.T) {
	tests := []struct {
		name      string
		mod       func(c *ProgramConfig)
		wantField string // nom de la clé YAML attendue dans l'erreur
	}{
		{"cmd vide", func(c *ProgramConfig) { c.Cmd = "" }, "cmd"},
		{"cmd que des espaces", func(c *ProgramConfig) { c.Cmd = "   " }, "cmd"},
		{"numprocs 0", func(c *ProgramConfig) { c.NumProcs = 0 }, "numprocs"},
		{"numprocs négatif", func(c *ProgramConfig) { c.NumProcs = -1 }, "numprocs"},
		{"umask -2", func(c *ProgramConfig) { c.Umask = -2 }, "umask"},
		{"umask 1000 (octal)", func(c *ProgramConfig) { c.Umask = 0o1000 }, "umask"},
		{"autorestart inconnu", func(c *ProgramConfig) { c.AutoRestart = "nawak" }, "autorestart"},
		{"autorestart vide", func(c *ProgramConfig) { c.AutoRestart = "" }, "autorestart"},
		{"exitcodes nil", func(c *ProgramConfig) { c.ExitCodes = nil }, "exitcodes"},
		{"exitcodes vide", func(c *ProgramConfig) { c.ExitCodes = []int{} }, "exitcodes"},
		{"exit code 256", func(c *ProgramConfig) { c.ExitCodes = []int{0, 256} }, "exitcodes"},
		{"exit code négatif", func(c *ProgramConfig) { c.ExitCodes = []int{-1} }, "exitcodes"},
		{"startsecs négatif", func(c *ProgramConfig) { c.StartSecs = -1 }, "startsecs"},
		{"startretries négatif", func(c *ProgramConfig) { c.StartRetries = -1 }, "startretries"},
		{"stopsignal inconnu", func(c *ProgramConfig) { c.StopSignal = "nawak" }, "stopsignal"},
		{"stopsignal vide", func(c *ProgramConfig) { c.StopSignal = "" }, "stopsignal"},
		// Si vous décidez d'accepter la forme avec préfixe (comme supervisor),
		// supprimez cette ligne.
		{"stopsignal avec préfixe SIG", func(c *ProgramConfig) { c.StopSignal = "SIGTERM" }, "stopsignal"},
		{"stopwaitsecs 0", func(c *ProgramConfig) { c.StopWaitSecs = 0 }, "stopwaitsecs"},
		{"stopwaitsecs négatif", func(c *ProgramConfig) { c.StopWaitSecs = -1 }, "stopwaitsecs"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := validConfig()
			tc.mod(&c)
			err := c.Validate()
			if err == nil {
				t.Fatalf("Validate() a renvoyé nil : la règle sur %q n'a rien détecté.\n"+
					"  valeur testée : %s\n"+
					"  config complète : %+v",
					tc.wantField, fieldValue(c, tc.wantField), c)
			}

			if got := fieldsOf(err); !slices.Equal(got, []string{tc.wantField}) {
				t.Errorf("champs signalés = %q, attendu exactement [%q]", got, tc.wantField)
			}

			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("errors.As ne trouve pas de *ValidationError dans : %v", err)
			}
			if ve.Program != "web" {
				t.Errorf("Program = %q, attendu %q", ve.Program, "web")
			}
			if ve.Reason == "" {
				t.Error("Reason est vide : l'utilisateur ne saura pas quoi corriger")
			}

			msg := err.Error()
			if !strings.Contains(msg, `program "web"`) || !strings.Contains(msg, tc.wantField) {
				t.Errorf("message peu clair : %q", msg)
			}
		})
	}
}

// ============================ Validate : plusieurs erreurs ============================

// Toutes les erreurs doivent être signalées d'un coup, pas seulement la première.
func TestValidate_MultipleErrors(t *testing.T) {
	c := validConfig()
	c.Cmd = ""
	c.NumProcs = 0
	c.AutoRestart = "nawak"
	c.StopWaitSecs = 0

	err := c.Validate()
	if err == nil {
		t.Fatal("des erreurs étaient attendues")
	}

	want := []string{"autorestart", "cmd", "numprocs", "stopwaitsecs"}
	if got := fieldsOf(err); !slices.Equal(got, want) {
		t.Errorf("champs signalés = %q, attendu %q", got, want)
	}

	// errors.Join sépare les messages par des retours à la ligne.
	if lines := strings.Count(err.Error(), "\n") + 1; lines != 4 {
		t.Errorf("%d lignes dans le message, attendu 4 :\n%v", lines, err)
	}
}

// ============================ Parse : cas valides ============================

const fullYAML = `
programs:
  zeta:
    cmd: "/bin/sh -c 'echo hello'"
    numprocs: 2
    umask: 022
    workingdir: /tmp
    autostart: false
    autorestart: always
    exitcodes:
      - 0
      - 2
    startsecs: 5
    startretries: 0
    stopsignal: USR1
    stopwaitsecs: 3
    stdout_logfile: /tmp/zeta.out
    stderr_logfile: /tmp/zeta.err
    env:
      STARTED_BY: taskmaster
      ANSWER: 42

  alpha:
    cmd: "sleep 1"
`

func TestParse_Valid(t *testing.T) {
	cfgs, err := Parse([]byte(fullYAML))
	if err != nil {
		t.Fatalf("erreur inattendue : %v", err)
	}

	// Le manager d'A attend une slice : elle doit être triée par nom.
	if got := names(cfgs); !slices.Equal(got, []string{"alpha", "zeta"}) {
		t.Fatalf("noms = %q, attendu [alpha zeta] (triés)", got)
	}

	// alpha : seulement cmd, donc tous les défauts.
	alpha := cfgs[0]
	normalizeEnv(&alpha)
	wantAlpha := validConfig()
	wantAlpha.Name = "alpha"
	if !reflect.DeepEqual(alpha, wantAlpha) {
		t.Errorf("alpha :\nobtenu  %+v\nattendu %+v", alpha, wantAlpha)
	}

	// zeta : toutes les valeurs du fichier.
	wantZeta := ProgramConfig{
		Name:          "zeta",
		Cmd:           "/bin/sh -c 'echo hello'",
		NumProcs:      2,
		Umask:         0o022,
		WorkingDir:    "/tmp",
		AutoStart:     false,
		AutoRestart:   "always",
		ExitCodes:     []int{0, 2},
		StartSecs:     5,
		StartRetries:  0,
		StopSignal:    "USR1",
		StopWaitSecs:  3,
		StdoutLogfile: "/tmp/zeta.out",
		StderrLogfile: "/tmp/zeta.err",
		Env:           map[string]string{"STARTED_BY": "taskmaster", "ANSWER": "42"},
	}
	if !reflect.DeepEqual(cfgs[1], wantZeta) {
		t.Errorf("zeta :\nobtenu  %+v\nattendu %+v", cfgs[1], wantZeta)
	}
}

// Comment la lib lit-elle le umask ? Ce test répond à la question au lieu de la supposer.
func TestParse_Umask(t *testing.T) {
	tests := []struct {
		yaml string
		want int
	}{
		{"022", 0o022},  // octal "à l'ancienne" (YAML 1.1) : c'est la forme à documenter
		{"0o22", 0o022}, // octal YAML 1.2
		{"077", 0o077},
		{"0777", 0o777},
		{"0", 0},
		// ⚠️ Le piège : sans 0 en tête, c'est du DÉCIMAL. 22 = 0o26.
		// Ce test documente le comportement, il ne le valide pas.
		{"22", 22},
	}
	for _, tc := range tests {
		t.Run("umask "+tc.yaml, func(t *testing.T) {
			data := "programs:\n  web:\n    cmd: \"true\"\n    umask: " + tc.yaml + "\n"
			cfgs, err := Parse([]byte(data))
			if err != nil {
				t.Fatalf("erreur inattendue : %v", err)
			}
			if got := cfgs[0].Umask; got != tc.want {
				t.Errorf("umask %s → %d (%04o), attendu %d (%04o)", tc.yaml, got, got, tc.want, tc.want)
			}
		})
	}

	t.Run("umask absent", func(t *testing.T) {
		cfgs, err := Parse([]byte("programs:\n  web:\n    cmd: \"true\"\n"))
		if err != nil {
			t.Fatalf("erreur inattendue : %v", err)
		}
		if got := cfgs[0].Umask; got != -1 {
			t.Errorf("umask absent → %d, attendu -1", got)
		}
	})
}

// Les zero values écrites explicitement dans le fichier ne doivent pas
// être remplacées par les défauts.
func TestParse_ExplicitZeroValuesKept(t *testing.T) {
	data := `
programs:
  web:
    cmd: "true"
    umask: 0
    autostart: false
    startsecs: 0
    startretries: 0
`
	cfgs, err := Parse([]byte(data))
	if err != nil {
		t.Fatalf("erreur inattendue : %v", err)
	}
	c := cfgs[0]
	if c.Umask != 0 {
		t.Errorf("umask = %d, attendu 0", c.Umask)
	}
	if c.AutoStart {
		t.Error("autostart: false écrit dans le fichier, mais AutoStart vaut true")
	}
	if c.StartSecs != 0 {
		t.Errorf("startsecs = %d, attendu 0", c.StartSecs)
	}
	if c.StartRetries != 0 {
		t.Errorf("startretries = %d, attendu 0", c.StartRetries)
	}
}

// ============================ Parse : erreurs de format ============================

func TestParse_Errors(t *testing.T) {
	tests := []struct {
		name        string
		data        string
		wantInError string // morceau attendu dans le message ("" = pas de vérification)
	}{
		{"fichier vide", "", ""},
		{"programs vide", "programs:\n", ""},
		{"programs map vide", "programs: {}\n", ""},
		{"clé inconnue dans un programme", "programs:\n  web:\n    cmd: \"true\"\n    autorestat: never\n", "autorestat"},
		{"clé inconnue au premier niveau", "programz:\n  web:\n    cmd: \"true\"\n", "programz"},
		{"mauvais type", "programs:\n  web:\n    cmd: \"true\"\n    numprocs: abc\n", ""},
		{"mauvais type pour exitcodes", "programs:\n  web:\n    cmd: \"true\"\n    exitcodes: zero\n", ""},
		{"syntaxe YAML invalide", "programs:\n  web:\n    cmd: [pas fermé\n", ""},
		{"tabulation au lieu d'espaces", "programs:\n\tweb:\n\t\tcmd: \"true\"\n", ""},
		{"programme en double", "programs:\n  web:\n    cmd: \"true\"\n  web:\n    cmd: \"false\"\n", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfgs, err := Parse([]byte(tc.data))
			if err == nil {
				t.Fatalf("une erreur était attendue, obtenu %d config(s)", len(cfgs))
			}
			if tc.wantInError != "" && !strings.Contains(err.Error(), tc.wantInError) {
				t.Errorf("le message ne mentionne pas %q : %v", tc.wantInError, err)
			}
		})
	}
}

// ============================ Parse : erreurs de validation ============================

// Parse doit appeler Validate : un fichier bien formé mais invalide est refusé,
// et les erreurs restent reconnaissables avec errors.As.
func TestParse_ValidationErrors(t *testing.T) {
	data := `
programs:
  web:
    cmd: "true"
    numprocs: 0
  worker:
    cmd: "true"
    autorestart: nawak
  ok:
    cmd: "true"
`
	cfgs, err := Parse([]byte(data))
	if err == nil {
		t.Fatalf("une erreur était attendue, obtenu %d config(s)", len(cfgs))
	}

	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("errors.As ne trouve pas de *ValidationError dans : %v", err)
	}

	// Les erreurs des DEUX programmes invalides doivent être signalées.
	if got := fieldsOf(err); !slices.Equal(got, []string{"autorestart", "numprocs"}) {
		t.Errorf("champs signalés = %q, attendu [autorestart numprocs]", got)
	}
	msg := err.Error()
	for _, name := range []string{`"web"`, `"worker"`} {
		if !strings.Contains(msg, name) {
			t.Errorf("le message ne mentionne pas le programme %s : %v", name, msg)
		}
	}
}

// Un programme déclaré sans aucun champ ne doit pas faire paniquer le parser.
func TestParse_EmptyProgram(t *testing.T) {
	cfgs, err := Parse([]byte("programs:\n  web:\n"))
	if err == nil {
		t.Fatalf("une erreur était attendue, obtenu %d config(s)", len(cfgs))
	}
	if got := fieldsOf(err); !slices.Equal(got, []string{"cmd"}) {
		t.Errorf("champs signalés = %q, attendu [cmd]", got)
	}
}

// ============================ Load ============================

func TestLoad_File(t *testing.T) {
	path := writeFile(t, fullYAML)

	cfgs, err := Load(path)
	if err != nil {
		t.Fatalf("erreur inattendue : %v", err)
	}
	if got := names(cfgs); !slices.Equal(got, []string{"alpha", "zeta"}) {
		t.Errorf("noms = %q, attendu [alpha zeta]", got)
	}
}

// Load et Parse doivent donner exactement le même résultat.
func TestLoad_SameAsParse(t *testing.T) {
	fromLoad, err := Load(writeFile(t, fullYAML))
	if err != nil {
		t.Fatal(err)
	}
	fromParse, err := Parse([]byte(fullYAML))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fromLoad, fromParse) {
		t.Errorf("Load et Parse diffèrent :\nLoad  %+v\nParse %+v", fromLoad, fromParse)
	}
}

// Fichier absent : l'erreur d'origine doit être emballée avec %w
// pour qu'on puisse la reconnaître avec errors.Is.
func TestLoad_MissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nexiste_pas.yaml")

	_, err := Load(path)
	if err == nil {
		t.Fatal("une erreur était attendue")
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("errors.Is(err, os.ErrNotExist) = false (oubli du %%w ?) : %v", err)
	}
}

// Le message d'erreur doit indiquer QUEL fichier pose problème.
func TestLoad_ErrorMentionsPath(t *testing.T) {
	path := writeFile(t, "programs:\n  web:\n    autorestat: never\n")

	_, err := Load(path)
	if err == nil {
		t.Fatal("une erreur était attendue")
	}
	if !strings.Contains(err.Error(), path) {
		t.Errorf("le message ne mentionne pas le fichier %s : %v", path, err)
	}
}

// Le fichier d'exemple du repo doit toujours rester valide.
// Ignoré s'il n'existe pas (le chemin est relatif au dossier config/).
func TestLoad_RepoExample(t *testing.T) {
	path := filepath.Join("..", "taskmaster.yaml")
	if _, err := os.Stat(path); err != nil {
		t.Skipf("%s introuvable", path)
	}
	cfgs, err := Load(path)
	if err != nil {
		t.Fatalf("le fichier d'exemple du repo est invalide : %v", err)
	}
	if len(cfgs) == 0 {
		t.Error("aucun programme chargé")
	}
}