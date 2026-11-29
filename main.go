package main

import (
	"fmt"
	"taskmaster/manager"
)

var cmd string = ""

func main() {
    cmd, args, error:= manager.SplitCmd(cmd)

	fmt.Println(cmd, args, error)
}