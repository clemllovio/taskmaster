package manager

import (
	"taskmaster/config"
)

// type RestartPolicy int

// const (
// 	RestartNever RestartPolicy = iota
// 	RestartAlways
// 	RestartUnexpected
// )

// func ParseRestartPolicy(s RestartPolicy) (RestartPolicy, error) {
// 	switch s {
// 	case "never":
// 		return RestartNever, nil
// 	case "always":
// 		return RestartAlways, nil
// 	case  "unexpected":
// 		return RestartUnexpected, nil
// 	default:
// 		return RestartNever, fmt.Errorf("invalid autorestart value: %q", s)
// 	}
// }

func isExpected(exitCode int, expected  []int) bool {
	for _, c := range expected {
		if c == exitCode {
			return true
		}
	}
	return false
}

func shouldRestart(policy config.RestartPolicy, exitCode int, expected []int) bool {
	switch policy {
	case config.RestartAlways:
		return true
	case config.RestartUnexpected:
		return !isExpected(exitCode, expected)
	default:
		return false
	}
}