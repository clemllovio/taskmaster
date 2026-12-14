package manager

import (
	"taskmaster/config"
)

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