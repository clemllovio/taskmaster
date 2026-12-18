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

	sh := shell.New(mgr)

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
	
	go func() {
		sig := <-sigChan
		log.Info("signal received: %v", sig)
		sh.Close()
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