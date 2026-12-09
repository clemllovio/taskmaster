package manager

import (
	"fmt"
)

func processName(name string, index, numprocs int) string {
	if numprocs <= 1 {
		return name
	}

	newname := fmt.Sprintf("%s_%d", name, index)

	return newname
}
