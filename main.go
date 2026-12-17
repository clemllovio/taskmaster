package main

import (
	"fmt"
	"os"
	"strings"
	"os/signal"
	"syscall"
	

	"taskmaster/config"
	"taskmaster/manager"
	"taskmaster/shell"
	"taskmaster/logger"
)

func main() {
	path := "taskmaster.yaml"
	if len(os.Args) > 1 {
		path = os.Args[1]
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

	// 3. le shell
	mgr, err := manager.New(cfgs, log)
	if err != nil {
		log.Error("manager: %v", err)
		log.Close()
		os.Exit(1)
	}

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
	
	go func() {
		sig := <-sigChan
		log.Info("signal received: %v", sig)
		
		exitCode := 0
		if err := mgr.Shutdown(); err != nil {
			log.Error("shutdown: %v", err)
			exitCode = 1
		}
		log.Info("taskmaster stopped")
    	log.Close()
		os.Exit(exitCode)
	}()


	if err := mgr.AutoStart(); err != nil  {
		log.Error("manager: %v", err)
	}

	sh := shell.New(mgr, os.Stdin, os.Stdout)
	err = sh.Run()
	if err != nil {
		log.Error("shell: %v", err)
	}
	
	if err := mgr.Shutdown(); err != nil {
		log.Error("shutdown: %v", err)
	}
	
	var mu sync.Mutex
	reload := func() error {
		mu.Lock()
		defer mu.Unlock()
		
		log.Info("reloading configuration from %q", path)
		newCfgs, err := config.Load(path)
		if err != nil {
			log.Error("error while reloading: %v, old config is kept", err)
			return fmt.Errorf("reload error: %v", err)
		}
		log.Info("configuration reloaded from %s: %d program(s)", path, len(newCfgs))
		if err := mgr.Reload(newCfgs); err != nil {log.Error("reload error: %v", err); return fmt.Errorf("reload error: %w", err)}
		return nil
	}

	log.Info("taskmaster stopped")
	log.Close()
	if err != nil {
		os.Exit(1)
	}
}