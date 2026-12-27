package main

import (
	"fmt"
	"os"
	"strings"
	"os/signal"
	"syscall"
	"sync"
	"slices"

	"taskmaster/config"
	"taskmaster/manager"
	"taskmaster/shell"
	"taskmaster/logger"
)

func main() {

	args := os.Args[1:]
	check := len(args) > 0 && args[0] == "check"
	if check {
		args = args[1:]
	}
	if len(args) > 1 {
			fmt.Fprintln(os.Stderr, "usage: taskmaster [check] [file]")
			os.Exit(2)
	}

	path := "taskmaster.yaml"
	if len(args) == 1 {
		path = args[0]
	}

	if check {
		os.Exit(runCheck(path))
	}

	// 1. le logger, en premier
	log, err := logger.Open("taskmaster.log", logger.Info)
	if err != nil {
		fmt.Fprintln(os.Stderr, "taskmaster:", err)
		os.Exit(1)
	}
	log.Info("taskmaster started")

	// 2. la config
	cfgs, err := config.Load(path)
	if err != nil {
		log.Error("%v", err)
		log.Close()                      // os.Exit ne lance pas les defer
		msg := strings.ReplaceAll(err.Error(), "\n", "\n  ")
		fmt.Fprintln(os.Stderr, "taskmaster:", msg)
		os.Exit(1)
	}
	log.Info("configuration loaded from %s: %d program(s)", path, len(cfgs))

	mgr, err := manager.New(cfgs, log)
	if err != nil {
		log.Error("manager: %v", err)
		log.Close()
		os.Exit(1)
	}
	
	
	var mu sync.Mutex
	reload := func() error {
		mu.Lock()
		defer mu.Unlock()
		
		log.Info("reloading configuration from %q", path)
		newCfgs, err := config.Load(path)
		if err != nil {
			log.Error("error while reloading: %v, old config is kept", err)
			return fmt.Errorf("reload error: %w", err)
		}
		log.Info("configuration reloaded from %s: %d program(s)", path, len(newCfgs))
		if err := mgr.Reload(newCfgs); err != nil {log.Error("reload error: %v", err); return fmt.Errorf("reload error: %w", err)}
		return nil
	}
	

	sh := shell.New(mgr)

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
	sigHupChan := make(chan os.Signal, 1)
	signal.Notify(sigHupChan, syscall.SIGHUP)
	
	go func() {
		sig := <-sigChan
		log.Info("signal received: %v", sig)
		sh.Close()		
	}()
	
	go func() {
		for sig := range sigHupChan {
			log.Info("signal received: %v", sig)
			_ = reload()
		}
    	}()


	if err := mgr.AutoStart(); err != nil  {
		log.Error("manager: %v", err)
	}

	err = sh.Run()
	if err != nil {
		log.Error("shell: %v", err)
	}
	
	if err := mgr.Shutdown(); err != nil {
		log.Error("shutdown: %v", err)
	}
	


	log.Info("taskmaster stopped")
	log.Close()
	if err != nil {
		os.Exit(1)
	}
}

// func runCheck(path string) int {
// 	cfgs, errs, fatal := config.LoadAll(path)
// 	if fatal != nil {
// 		msg := strings.ReplaceAll(fatal.Error(), "\n", "\n  ")
// 		fmt.Fprintf(os.Stderr, "taskmaster: %v\n", msg)
// 		return 1
// 	}

// 	issues := config.IssuesFromErrors(errs)
// 	issues = append(issues, config.Check(cfgs)...)
// 	for _, issue := range issues {
// 		fmt.Println(issue)
// 	}
// 	if config.HasErrors(issues) {
// 		return 1
// 	}
	
// 	fmt.Printf("taskmaster: configuration file %s is valid\n", path)
// 	return 0
// }


func runCheck(path string) int {
	cfgs, errs, fatal := config.LoadAll(path)
	if fatal != nil {
		msg := strings.ReplaceAll(fatal.Error(), "\n", "\n  ")
		fmt.Fprintf(os.Stderr, "taskmaster: %v\n", msg)
		return 1
	}
 
	for _, c := range cfgs {
		fmt.Println(c.Format())
	}
 
	issues := config.IssuesFromErrors(errs)
	issues = append(issues, config.Check(cfgs)...)

	slices.SortStableFunc(issues, func(a, b config.Issue) int {
		return strings.Compare(a.Program, b.Program)
	})

	last := "\x00"
	for _, issue := range issues {
		if issue.Program != last {
			if last != "\x00" {
				fmt.Println()
			}
			last = issue.Program
		}
		fmt.Println(issue)
	}

	nErr, nWarn := 0, 0
	for _, i := range issues {
		if i.Severity == config.Error {
			nErr++
		} else {
			nWarn++
		}
	}
	if nErr > 0 {
		fmt.Printf("\n%s: %d error(s), %d warning(s)\n", path, nErr, nWarn)
		return 1
	}
	fmt.Printf("\n%s: configuration OK (%d warning(s))\n", path, nWarn)
	return 0
}