package main

import (
	"fmt"
	"os"
	"strings"
	"os/signal"
	"syscall"
	"sync"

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
	

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
	sigHupChan := make(chan os.Signal, 1)
	signal.Notify(sigHupChan, syscall.SIGHUP)
	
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
	
	go func() {
		for sig := range sigHupChan {
			log.Info("signal received: %v", sig)
			_ = reload()
		}
    	}()


	if err := mgr.AutoStart(); err != nil  {
		log.Error("manager: %v", err)
	}
	
	// 3. le shell
	sh := shell.New(mgr, reload, os.Stdin, os.Stdout)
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