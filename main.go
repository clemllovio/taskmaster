package main

import (
	"fmt"
	"os"
	// "time"

	"taskmaster/config"
	// "taskmaster/manager"
)

func main() {
	path := "taskmaster.yaml"
	if len(os.Args) > 1 {
		path = os.Args[1]		
	}
	
	cfgs, err := config.Load(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "taskmaster:", err)
		os.Exit(1)
	}
	for _, cfg := range cfgs {
		fmt.Printf("%+v\n", cfg)
	}
	
	// cfgs := []config.ProgramConfig{
	// 	{Name: "A", Cmd: "sleep 1", AutoRestart: "always", ExitCodes: []int{0}, StartSecs: 0, NumProcs: 1},
	// 	{Name: "B", Cmd: "false", AutoRestart: "unexpected", ExitCodes: []int{0}, StartSecs: 0, NumProcs: 1},
	// 	{Name: "C", Cmd: "false", AutoRestart: "unexpected", ExitCodes: []int{1}, StartSecs: 0, NumProcs: 1},
	// 	{Name: "D", Cmd: "true", AutoRestart: "never", ExitCodes: []int{0}, StartSecs: 0, NumProcs: 1},
	// }

	// if err := manager.Demo(cfgs, 8*time.Second); err != nil {
	// 	fmt.Fprintln(os.Stderr, "error:", err)
	// 	os.Exit(1)
	// }
}
