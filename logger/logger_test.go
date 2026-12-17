package logger

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// Lancer depuis la racine du repo, AVEC le détecteur de races :
//   gotestsum --format testname -- -race ./logger/

// ============================ Helpers ============================

// Une heure fixe : les lignes écrites sont alors toujours identiques.
var fixedTime = time.Date(2026, 12, 15, 14, 9, 3, 0, time.Local)

const fixedDate = "2026-12-15 14:09:03"

// newTestLogger crée un logger qui écrit dans un buffer, avec l'horloge figée.
func newTestLogger(min Level) (*Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	l := New(&buf, min)
	l.now = func() time.Time { return fixedTime }
	return l, &buf
}

// lines renvoie les lignes écrites, sans la dernière ligne vide.
func lines(buf *bytes.Buffer) []string {
	s := strings.TrimSuffix(buf.String(), "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// Le format d'une ligne : date, heure, niveau entre crochets, message.
var lineRegexp = regexp.MustCompile(`^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2} \[(DEBUG|INFO|WARN|ERROR)\] +\S.*$`)

// ============================ Level ============================

func TestLevel_String(t *testing.T) {
	tests := []struct {
		level Level
		want  string
	}{
		{Debug, "DEBUG"},
		{Info, "INFO"},
		{Warn, "WARN"},
		{Error, "ERROR"},
		{Level(42), "UNKNOWN"},
		{Level(-1), "UNKNOWN"},
	}
	for _, tc := range tests {
		if got := tc.level.String(); got != tc.want {
			t.Errorf("Level(%d).String() = %q, attendu %q", int(tc.level), got, tc.want)
		}
	}
}

// Le filtrage repose sur cet ordre : du moins grave au plus grave.
func TestLevel_Order(t *testing.T) {
	if !(Debug < Info && Info < Warn && Warn < Error) {
		t.Errorf("ordre des niveaux incorrect : Debug=%d Info=%d Warn=%d Error=%d", Debug, Info, Warn, Error)
	}
}

// fmt doit utiliser String() tout seul (interface Stringer, leçon 3).
func TestLevel_Stringer(t *testing.T) {
	if got := fmt.Sprintf("%v", Warn); got != "WARN" {
		t.Errorf("fmt.Sprintf(\"%%v\", Warn) = %q, attendu \"WARN\"", got)
	}
}

// ============================ Format des lignes ============================

// Les lignes exactes, au caractère près, pour chaque niveau.
func TestLog_ExactFormat(t *testing.T) {
	tests := []struct {
		name string
		log  func(l *Logger)
		want string
	}{
		{"debug", func(l *Logger) { l.Debug("checking %s", "config") }, fixedDate + " [DEBUG] checking config\n"},
		{"info", func(l *Logger) { l.Info("%s: started (pid %d)", "nginx", 4242) }, fixedDate + " [INFO]  nginx: started (pid 4242)\n"},
		{"warn", func(l *Logger) { l.Warn("%s: exited (exit code %d)", "worker_0", 1) }, fixedDate + " [WARN]  worker_0: exited (exit code 1)\n"},
		{"error", func(l *Logger) { l.Error("cron: too many retries") }, fixedDate + " [ERROR] cron: too many retries\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			l, buf := newTestLogger(Debug)
			tc.log(l)
			if got := buf.String(); got != tc.want {
				t.Errorf("\nobtenu  %q\nattendu %q", got, tc.want)
			}
		})
	}
}

// Les messages commencent tous à la même colonne, quel que soit le niveau.
func TestLog_MessagesAligned(t *testing.T) {
	l, buf := newTestLogger(Debug)
	l.Debug("msg")
	l.Info("msg")
	l.Warn("msg")
	l.Error("msg")

	col := -1
	for _, line := range lines(buf) {
		idx := strings.Index(line, "msg")
		if col == -1 {
			col = idx
		} else if idx != col {
			t.Errorf("ligne %q : message en colonne %d, attendu %d", line, idx, col)
		}
	}
}

// Les arguments doivent arriver à leur place (oubli des ... → "[x 1]%!d(MISSING)").
func TestLog_ArgsForwarded(t *testing.T) {
	l, buf := newTestLogger(Debug)
	l.Info("%s=%d, %v", "x", 1, true)
	if got := buf.String(); !strings.HasSuffix(got, " x=1, true\n") {
		t.Errorf("ligne = %q, attendu qu'elle finisse par \" x=1, true\"", got)
	}
}

func TestLog_NoArgs(t *testing.T) {
	l, buf := newTestLogger(Debug)
	l.Info("taskmaster started")
	if got := buf.String(); got != fixedDate+" [INFO]  taskmaster started\n" {
		t.Errorf("ligne = %q", got)
	}
}

// Une ligne par appel, sans ligne vide (attrape un \n en double).
func TestLog_OneLinePerCall(t *testing.T) {
	l, buf := newTestLogger(Debug)
	l.Info("un")
	l.Info("deux")
	l.Info("trois")

	got := lines(buf)
	if len(got) != 3 {
		t.Fatalf("%d lignes, attendu 3 :\n%q", len(got), buf.String())
	}
	for _, line := range got {
		if !lineRegexp.MatchString(line) {
			t.Errorf("ligne mal formée : %q", line)
		}
	}
}

// Le logger doit lire l'heure à CHAQUE ligne, via le champ now.
func TestLog_UsesClock(t *testing.T) {
	var buf bytes.Buffer
	l := New(&buf, Debug)
	current := fixedTime
	l.now = func() time.Time { return current }

	l.Info("un")
	current = current.Add(90 * time.Second)
	l.Info("deux")

	got := lines(&buf)
	if len(got) != 2 {
		t.Fatalf("%d lignes, attendu 2", len(got))
	}
	if !strings.HasPrefix(got[0], "2026-12-15 14:09:03 ") {
		t.Errorf("1re ligne = %q, attendu l'heure 14:09:03", got[0])
	}
	if !strings.HasPrefix(got[1], "2026-12-15 14:10:33 ") {
		t.Errorf("2e ligne = %q, attendu l'heure 14:10:33", got[1])
	}
}

// New doit utiliser la vraie horloge par défaut.
func TestNew_UsesRealClock(t *testing.T) {
	var buf bytes.Buffer
	before := time.Now().Truncate(time.Second)
	New(&buf, Debug).Info("now")
	after := time.Now()

	date, err := time.ParseInLocation("2006-01-02 15:04:05", buf.String()[:19], time.Local)
	if err != nil {
		t.Fatalf("date illisible dans %q : %v", buf.String(), err)
	}
	if date.Before(before) || date.After(after) {
		t.Errorf("date écrite %v, attendu entre %v et %v", date, before, after)
	}
}

// ============================ Filtrage par niveau ============================

func TestLog_MinLevel(t *testing.T) {
	tests := []struct {
		min  Level
		want []string // niveaux qui doivent apparaître
	}{
		{Debug, []string{"DEBUG", "INFO", "WARN", "ERROR"}},
		{Info, []string{"INFO", "WARN", "ERROR"}},
		{Warn, []string{"WARN", "ERROR"}},
		{Error, []string{"ERROR"}},
	}
	for _, tc := range tests {
		t.Run("min "+tc.min.String(), func(t *testing.T) {
			l, buf := newTestLogger(tc.min)
			l.Debug("d")
			l.Info("i")
			l.Warn("w")
			l.Error("e")

			var got []string
			for _, line := range lines(buf) {
				m := lineRegexp.FindStringSubmatch(line)
				if m == nil {
					t.Fatalf("ligne mal formée : %q", line)
				}
				got = append(got, m[1])
			}
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Errorf("niveaux écrits = %v, attendu %v", got, tc.want)
			}
		})
	}
}

// ============================ Concurrence ============================

// 50 goroutines écrivent 200 lignes chacune en même temps.
// Aucune ligne ne doit être perdue, coupée ou mélangée avec une autre.
// À lancer avec -race : sans mutex, le détecteur signale une data race.
func TestLog_Concurrent(t *testing.T) {
	const goroutines, perGoroutine = 50, 200

	var buf bytes.Buffer
	l := New(&buf, Debug)

	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perGoroutine; i++ {
				l.Info("g%02d-%03d", g, i)
			}
		}()
	}
	wg.Wait()

	got := lines(&buf)
	if len(got) != goroutines*perGoroutine {
		t.Fatalf("%d lignes, attendu %d (lignes perdues ou mélangées)", len(got), goroutines*perGoroutine)
	}

	seen := make(map[string]bool, len(got))
	for _, line := range got {
		if !lineRegexp.MatchString(line) {
			t.Fatalf("ligne mal formée (deux écritures mélangées ?) : %q", line)
		}
		id := line[strings.LastIndex(line, " ")+1:]
		if seen[id] {
			t.Fatalf("ligne %q écrite deux fois", id)
		}
		seen[id] = true
	}
}

func TestLog_NilLogger(t *testing.T) {
	var l *Logger

	l.Debug("d")
	l.Info("i %d", 1)
	l.Warn("w")
	l.Error("e")
}