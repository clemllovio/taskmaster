package manager

import (
	"testing"

	"taskmaster/config"
)

func TestIsExpected(t *testing.T) {
	tests := []struct {
		name     string
		exitCode int
		expected []int
		want     bool
	}{
		{"code present (seul)", 0, []int{0}, true},
		{"code present (parmi plusieurs)", 2, []int{0, 2, 42}, true},
		{"code present en derniere position", 42, []int{0, 2, 42}, true},
		{"code absent", 1, []int{0, 2}, false},
		{"liste vide", 0, []int{}, false},
		{"liste nil", 0, nil, false},
		{"code negatif (process tue par un signal)", -1, []int{0}, false},
		{"code negatif present dans la liste", -1, []int{-1}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isExpected(tt.exitCode, tt.expected); got != tt.want {
				t.Errorf("isExpected(%d, %v) = %v; want %v", tt.exitCode, tt.expected, got, tt.want)
			}
		})
	}
}

func TestShouldRestart(t *testing.T) {
	tests := []struct {
		name     string
		policy   config.RestartPolicy
		exitCode int
		expected []int
		want     bool
	}{
		// always : on ignore completement le code de sortie
		{"always, code attendu", config.RestartAlways, 0, []int{0}, true},
		{"always, code inattendu", config.RestartAlways, 1, []int{0}, true},
		{"always, liste vide", config.RestartAlways, 0, nil, true},

		// never : jamais, quel que soit le code
		{"never, code attendu", config.RestartNever, 0, []int{0}, false},
		{"never, code inattendu", config.RestartNever, 1, []int{0}, false},

		// unexpected : seulement si le code n'est pas dans la liste
		{"unexpected, code attendu", config.RestartUnexpected, 0, []int{0}, false},
		{"unexpected, code attendu parmi plusieurs", config.RestartUnexpected, 2, []int{0, 2}, false},
		{"unexpected, code inattendu", config.RestartUnexpected, 1, []int{0}, true},
		{"unexpected, liste vide", config.RestartUnexpected, 0, nil, true},

		// politique inconnue ou vide : comportement par defaut = pas de restart
		{"politique vide", config.RestartPolicy(""), 1, []int{0}, false},
		{"politique inconnue", config.RestartPolicy("nawak"), 1, []int{0}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := shouldRestart(tt.policy, tt.exitCode, tt.expected)
			if got != tt.want {
				t.Errorf("shouldRestart(%q, %d, %v) = %v; want %v",
					tt.policy, tt.exitCode, tt.expected, got, tt.want)
			}
		})
	}
}