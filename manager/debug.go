package manager

import (
	"fmt"
	"time"

	"taskmaster/config"
)

// Demo lance tous les programmes et affiche l'état de chaque process toutes les 500 ms.
func Demo(cfgs []config.ProgramConfig, duration time.Duration) error {
	var procs []*Process
	for _, cfg := range cfgs {
		prog, err := newProgram(cfg.Name, cfg)
		if err != nil {
			return err
		}
		procs = append(procs, prog.Processes...)
	}

	for _, p := range procs {
		if err := p.Start(); err != nil {
			return fmt.Errorf("start %s: %w", p.Name, err)
		}
	}

	begin := time.Now()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for time.Since(begin) < duration {
		<-ticker.C
		fmt.Printf("--- t=%.1fs\n", time.Since(begin).Seconds())
		for _, p := range procs {
			p.mutex.Lock()
			fmt.Printf("%-8s state=%-9v pid=%-6d exit=%d\n", p.Name, p.state, p.pid, p.exitCode)
			p.mutex.Unlock()
		}
	}
	return nil
}