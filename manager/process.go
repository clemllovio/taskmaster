package manager

import (
	"fmt"
    "strings"
	"errors"
)

var (
	errEmptyCmd	= errors.New("empty command")
)

func SplitCmd(cmd string) (string, []string, error){
	var splittedCmd []string = strings.Fields(cmd)


	if len(splittedCmd) == 0 {
		return "", nil, errEmptyCmd
	}

	// return cmd, args, error
	return splittedCmd[0], splittedCmd[1:], nil
}
