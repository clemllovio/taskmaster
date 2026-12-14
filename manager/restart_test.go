package manager

import "testing"

func TestShouldRestart(t *testing.T) {
	tests := []struct {
		name     string
		policy   RestartPolicy
		exitCode int
		expected []int
		want     bool
	}{
		// never : jamais relancé
		{"never + exit 0", RestartNever, 0, []int{0}, false},
		{"never + exit 1", RestartNever, 1, []int{0}, false},

		// always : toujours relancé
		{"always + exit 0", RestartAlways, 0, []int{0}, true},
		{"always + exit 1", RestartAlways, 1, []int{0}, true},
		{"always + code attendu", RestartAlways, 2, []int{0, 2}, true},

		// unexpected : relancé seulement si le code n'est pas dans exitcodes
		{"unexpected + exit 0 (attendu)", RestartUnexpected, 0, []int{0}, false},
		{"unexpected + exit 1 (inattendu)", RestartUnexpected, 1, []int{0}, true},
		{"unexpected + exit 2 dans [0,2]", RestartUnexpected, 2, []int{0, 2}, false},
		{"unexpected + exit 0 dans [0,2]", RestartUnexpected, 0, []int{0, 2}, false},
		{"unexpected + exit 1 dans [0,2]", RestartUnexpected, 1, []int{0, 2}, true},
		{"unexpected + exit 137 (kill)", RestartUnexpected, 137, []int{0}, true},
		{"unexpected + liste non triée", RestartUnexpected, 2, []int{5, 2, 0}, false},
		{"unexpected + liste vide", RestartUnexpected, 0, []int{}, true},
		{"unexpected + liste nil", RestartUnexpected, 0, nil, true},
		{"unexpected + code -1 (signal)", RestartUnexpected, -1, []int{0}, true},

		// valeur de politique inconnue : par sécurité, pas de relance
		{"politique inconnue", RestartPolicy(99), 1, []int{0}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := shouldRestart(tt.policy, tt.exitCode, tt.expected)
			if got != tt.want {
				t.Errorf("shouldRestart(%v, %d, %v) = %v, attendu %v",
					tt.policy, tt.exitCode, tt.expected, got, tt.want)
			}
		})
	}
}

func TestIsExpected(t *testing.T) {
	tests := []struct {
		name     string
		exitCode int
		expected []int
		want     bool
	}{
		{"présent", 2, []int{0, 2}, true},
		{"absent", 1, []int{0, 2}, false},
		{"liste vide", 0, []int{}, false},
		{"liste nil", 0, nil, false},
		{"non triée", 3, []int{5, 3, 1}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isExpected(tt.exitCode, tt.expected); got != tt.want {
				t.Errorf("isExpected(%d, %v) = %v, attendu %v",
					tt.exitCode, tt.expected, got, tt.want)
			}
		})
	}
}

func TestParseRestartPolicy(t *testing.T) {
	tests := []struct {
		input   string
		want    RestartPolicy
		wantErr bool
	}{
		{"never", RestartNever, false},
		{"always", RestartAlways, false},
		{"unexpected", RestartUnexpected, false},
		{"banane", RestartNever, true},
		{"", RestartNever, true},
		{"Always", RestartNever, true}, // sensible à la casse
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := ParseRestartPolicy(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseRestartPolicy(%q) erreur = %v, wantErr = %v",
					tt.input, err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("ParseRestartPolicy(%q) = %v, attendu %v",
					tt.input, got, tt.want)
			}
		})
	}
}