package logger

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Tests d'Open et Close. À lancer avec le reste :
//   gotestsum --format testname -- -race ./logger/

func readLog(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("lecture de %s : %v", path, err)
	}
	return string(b)
}

// ============================ Open ============================

func TestOpen_CreatesFileAndWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "taskmaster.log")

	l, err := Open(path, Debug)
	if err != nil {
		t.Fatalf("Open : %v", err)
	}
	l.Info("taskmaster started")
	if err := l.Close(); err != nil {
		t.Fatalf("Close : %v", err)
	}

	content := readLog(t, path)
	got := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
	if len(got) != 1 {
		t.Fatalf("%d lignes, attendu 1 :\n%q", len(got), content)
	}
	if !lineRegexp.MatchString(got[0]) || !strings.HasSuffix(got[0], " taskmaster started") {
		t.Errorf("ligne = %q", got[0])
	}
}

// Un nouveau lancement ne doit pas effacer les lignes des lancements précédents (O_APPEND).
func TestOpen_Appends(t *testing.T) {
	path := filepath.Join(t.TempDir(), "taskmaster.log")
	if err := os.WriteFile(path, []byte("ancienne ligne\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, msg := range []string{"premier lancement", "second lancement"} {
		l, err := Open(path, Debug)
		if err != nil {
			t.Fatalf("Open : %v", err)
		}
		l.Info("%s", msg)
		if err := l.Close(); err != nil {
			t.Fatalf("Close : %v", err)
		}
	}

	got := strings.Split(strings.TrimSuffix(readLog(t, path), "\n"), "\n")
	if len(got) != 3 {
		t.Fatalf("%d lignes, attendu 3 (les anciennes doivent être conservées) :\n%q", len(got), got)
	}
	if got[0] != "ancienne ligne" {
		t.Errorf("1re ligne = %q : le contenu existant a été écrasé", got[0])
	}
	if !strings.HasSuffix(got[1], "premier lancement") || !strings.HasSuffix(got[2], "second lancement") {
		t.Errorf("lignes dans le mauvais ordre : %q", got[1:])
	}
}

// Le niveau minimum doit aussi s'appliquer à un logger ouvert avec Open.
func TestOpen_MinLevel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "taskmaster.log")
	l, err := Open(path, Warn)
	if err != nil {
		t.Fatal(err)
	}
	l.Info("ignoré")
	l.Error("écrit")
	l.Close()

	content := readLog(t, path)
	if strings.Contains(content, "ignoré") || !strings.Contains(content, "écrit") {
		t.Errorf("contenu = %q, attendu seulement la ligne ERROR", content)
	}
}

// Le fichier ne doit pas être modifiable par tout le monde.
func TestOpen_NotWorldWritable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "taskmaster.log")
	l, err := Open(path, Debug)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm&0o002 != 0 {
		t.Errorf("droits = %v : le fichier de log est modifiable par tout le monde", perm)
	}
}

func TestOpen_Errors(t *testing.T) {
	dir := t.TempDir()
	tests := []struct {
		name   string
		path   string
		wantIs error // erreur d'origine attendue (nil = pas de vérification)
	}{
		{"dossier inexistant", filepath.Join(dir, "nexiste_pas", "taskmaster.log"), fs.ErrNotExist},
		{"le chemin est un dossier", dir, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			l, err := Open(tc.path, Debug)
			if err == nil {
				l.Close()
				t.Fatal("une erreur était attendue")
			}
			if l != nil {
				t.Errorf("le logger devrait être nil en cas d'erreur")
			}
			if tc.wantIs != nil && !errors.Is(err, tc.wantIs) {
				t.Errorf("errors.Is(err, %v) = false (oubli du %%w ?) : %v", tc.wantIs, err)
			}
		})
	}
}

// ============================ Close ============================

// Close doit VRAIMENT fermer le fichier ouvert par Open.
func TestClose_ClosesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "taskmaster.log")
	l, err := Open(path, Debug)
	if err != nil {
		t.Fatal(err)
	}

	f, ok := l.out.(*os.File)
	if !ok {
		t.Fatalf("l.out est un %T, attendu le *os.File ouvert par Open", l.out)
	}
	if err := l.Close(); err != nil {
		t.Fatalf("Close : %v", err)
	}

	// Un fichier fermé refuse toute écriture.
	if _, err := f.Write([]byte("x")); !errors.Is(err, os.ErrClosed) {
		t.Errorf("le fichier est toujours ouvert après Close (le champ file a-t-il été rempli dans Open ?)")
	}
}

// Close peut être appelé plusieurs fois sans erreur (idempotent).
func TestClose_Twice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "taskmaster.log")
	l, err := Open(path, Debug)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatalf("1er Close : %v", err)
	}
	if err := l.Close(); err != nil {
		t.Errorf("2e Close : %v, attendu nil", err)
	}
}

// Un logger créé avec New ne ferme pas ce qu'il n'a pas ouvert.
func TestClose_WithoutFile(t *testing.T) {
	var buf bytes.Buffer
	l := New(&buf, Debug)
	if err := l.Close(); err != nil {
		t.Errorf("Close sur un logger sans fichier = %v, attendu nil", err)
	}
	l.Info("toujours utilisable")
	if !strings.Contains(buf.String(), "toujours utilisable") {
		t.Error("après Close, un logger créé avec New doit continuer d'écrire dans son Writer")
	}
}