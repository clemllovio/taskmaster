package manager

import (
	"slices"
	"testing"
)

func TestSplitCmd(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantProg string
		wantArgs []string
		wantErr  bool
	}{
		{"programme et un argument", "sleep 2", "sleep", []string{"2"}, false},
		{"espaces multiples", "  ls   -la ", "ls", []string{"-la"}, false},
		{"programme seul", "true", "true", nil, false},
		{"plusieurs arguments", "echo a b c", "echo", []string{"a", "b", "c"}, false},
		{"tabulation", "echo\ta", "echo", []string{"a"}, false},
		{"chaîne vide", "", "", nil, true},
		{"que des espaces", "   ", "", nil, true},
		{"guillemets doubles", `sh -c "exit 3"`, "sh", []string{"-c", "exit 3"}, false},
		{"apostrophes", `echo 'a b'`, "echo", []string{"a b"}, false},
		{"collage", `echo a"b c"d`, "echo", []string{"ab cd"}, false},
		{"mot vide", `echo ""`, "echo", []string{""}, false},
		{"apostrophe dans guillemets", `echo "it's"`, "echo", []string{"it's"}, false},
		{"guillemet dans apostrophes", `echo '"'`, "echo", []string{`"`}, false},
		{"échappement hors guillemets", `echo a\ b`, "echo", []string{"a b"}, false},
		{"échappement dans guillemets", `echo "a\"b"`, "echo", []string{`a"b`}, false},
		{"antislash littéral dans apostrophes", `echo 'a\b'`, "echo", []string{`a\b`}, false},
		{"accents", `echo "été"`, "echo", []string{"été"}, false},
		{"guillemet non fermé", `echo "abc`, "", nil, true},
		{"apostrophe non fermée", `echo 'abc`, "", nil, true},
		{"antislash final", `echo abc\`, "", nil, true},
		{"que des guillemets vides", `""`, "", nil, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			prog, args, err := splitCmd(tc.input)

			if (err != nil) != tc.wantErr {
				t.Fatalf("erreur = %v, erreur attendue = %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return // inutile de vérifier le reste
			}
			if prog != tc.wantProg {
				t.Errorf("programme = %q, attendu %q", prog, tc.wantProg)
			}
			if !slices.Equal(args, tc.wantArgs) {
				t.Errorf("arguments = %q, attendus %q", args, tc.wantArgs)
			}
		})
	}
}