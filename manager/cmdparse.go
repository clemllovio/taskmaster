package manager

import "taskmaster/cmdline"

func splitCmd(cmd string) (string, []string, error) { return cmdline.Split(cmd) }