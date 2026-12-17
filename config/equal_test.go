package config

import (
	"reflect"
	"testing"
)

// Lancer : gotestsum --format testname -- -run Equal ./config/

func fullConfig() ProgramConfig {
	return ProgramConfig{
		Name:          "web",
		Cmd:           "sleep 1",
		NumProcs:      2,
		Umask:         0o022,
		WorkingDir:    "/tmp",
		AutoStart:     true,
		AutoRestart:   RestartUnexpected,
		ExitCodes:     []int{0, 2},
		StartSecs:     1,
		StartRetries:  3,
		StopSignal:    SigTerm,
		StopWaitSecs:  10,
		StdoutLogfile: "/tmp/out.log",
		StderrLogfile: "/tmp/err.log",
		Env:           map[string]string{"A": "1"},
	}
}

// Une config est égale à elle-même, et à une copie indépendante.
func TestEqual_Same(t *testing.T) {
	a, b := fullConfig(), fullConfig()
	if !a.Equal(a) {
		t.Error("une config doit être égale à elle-même")
	}
	if !a.Equal(b) || !b.Equal(a) {
		t.Error("deux configs identiques doivent être égales (dans les deux sens)")
	}
}

// Pour CHAQUE champ de ProgramConfig, modifier ce seul champ doit rendre les configs différentes.
// Ce test parcourt la struct avec reflect : si un champ est ajouté à ProgramConfig
// mais oublié dans Equal, il échouera en nommant ce champ.
func TestEqual_DetectsEveryField(t *testing.T) {
	typ := reflect.TypeOf(ProgramConfig{})
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		t.Run(field.Name, func(t *testing.T) {
			a := fullConfig()
			b := fullConfig()
			v := reflect.ValueOf(&b).Elem().Field(i)

			switch v.Kind() {
			case reflect.String:
				v.SetString(v.String() + "_changed")
			case reflect.Int:
				v.SetInt(v.Int() + 1)
			case reflect.Bool:
				v.SetBool(!v.Bool())
			case reflect.Slice:
				v.Set(reflect.Append(v, reflect.ValueOf(99)))
			case reflect.Map:
				m := reflect.MakeMap(v.Type())
				for _, k := range v.MapKeys() {
					m.SetMapIndex(k, v.MapIndex(k))
				}
				m.SetMapIndex(reflect.ValueOf("NEW_KEY"), reflect.ValueOf("x"))
				v.Set(m)
			default:
				t.Fatalf("type %s non géré par ce test : à ajouter", v.Kind())
			}

			if a.Equal(b) {
				t.Errorf("le champ %s a changé, mais Equal renvoie true (champ oublié dans Equal ?)", field.Name)
			}
			if b.Equal(a) {
				t.Errorf("le champ %s a changé, mais Equal renvoie true dans l'autre sens", field.Name)
			}
		})
	}
}

// Modifier b ne doit pas toucher a : sinon les tests ci-dessus ne prouveraient rien.
func TestEqual_FullConfigIsIndependent(t *testing.T) {
	a, b := fullConfig(), fullConfig()
	b.ExitCodes[0] = 42
	b.Env["A"] = "2"
	if a.ExitCodes[0] != 0 || a.Env["A"] != "1" {
		t.Fatal("fullConfig partage ses slices ou ses maps")
	}
}

func TestEqual_ExitCodes(t *testing.T) {
	tests := []struct {
		name string
		a, b []int
		want bool
	}{
		{"identiques", []int{0, 2}, []int{0, 2}, true},
		{"nil et vide", nil, []int{}, true},
		{"b plus courte (ne doit pas paniquer)", []int{0, 2}, []int{0}, false},
		{"b plus longue", []int{0}, []int{0, 2}, false},
		{"valeur différente", []int{0, 2}, []int{0, 3}, false},
		// L'ordre compte : c'est un choix simple. Changer l'ordre provoque un redémarrage inutile, mais sans danger.
		{"ordre différent", []int{0, 2}, []int{2, 0}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a, b := fullConfig(), fullConfig()
			a.ExitCodes, b.ExitCodes = tc.a, tc.b
			if got := a.Equal(b); got != tc.want {
				t.Errorf("ExitCodes %v et %v : Equal = %v, attendu %v", tc.a, tc.b, got, tc.want)
			}
			if got := b.Equal(a); got != tc.want {
				t.Errorf("ExitCodes %v et %v (dans l'autre sens) : Equal = %v, attendu %v", tc.b, tc.a, got, tc.want)
			}
		})
	}
}

func TestEqual_Env(t *testing.T) {
	tests := []struct {
		name string
		a, b map[string]string
		want bool
	}{
		{"identiques", map[string]string{"A": "1"}, map[string]string{"A": "1"}, true},
		// "env: {}" dans le YAML ne doit pas provoquer de redémarrage.
		{"nil et vide", nil, map[string]string{}, true},
		{"valeur différente", map[string]string{"A": "1"}, map[string]string{"A": "2"}, false},
		{"clé en plus", map[string]string{"A": "1"}, map[string]string{"A": "1", "B": "2"}, false},
		{"clé différente", map[string]string{"A": "1"}, map[string]string{"B": "1"}, false},
		{"valeur vide et clé absente", map[string]string{"A": ""}, map[string]string{}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a, b := fullConfig(), fullConfig()
			a.Env, b.Env = tc.a, tc.b
			if got := a.Equal(b); got != tc.want {
				t.Errorf("Env %v et %v : Equal = %v, attendu %v", tc.a, tc.b, got, tc.want)
			}
			if got := b.Equal(a); got != tc.want {
				t.Errorf("Env %v et %v (dans l'autre sens) : Equal = %v, attendu %v", tc.b, tc.a, got, tc.want)
			}
		})
	}
}