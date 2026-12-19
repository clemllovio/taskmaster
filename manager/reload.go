package manager

import (
	"errors"
	"fmt"
	"sync"
	
	"taskmaster/config"
)


func (m *manager) Reload(cfgs []config.ProgramConfig) error {
	m.log.Info("reload requested")

	m.mutex.Lock()
	if m.shuttingDown {
		m.mutex.Unlock()
		return errors.New("taskmaster shutting down")
	}

	diff := config.ComputeDiff(m.configsLocked(), cfgs)

	var progs []*Program
	for _, cfg := range diff.Added {
		prog, err := newProgram(cfg.Name, cfg, m.log)
		if err != nil {m.mutex.Unlock(); return fmt.Errorf("reload aborted: %w", err)}
		progs = append(progs, prog)
	}
	
	for _, cfg := range diff.Changed {
		prog, err := newProgram(cfg.Name, cfg, m.log)
		if err != nil {m.mutex.Unlock(); return fmt.Errorf("reload aborted: %w", err)}
		progs = append(progs, prog)
	}
	
	var toStop []*Program
	for _, name := range diff.Removed {
		toStop = append(toStop, m.removeProgramLocked(name))
	}
	for _, cfg := range diff.Changed {
		toStop = append(toStop, m.removeProgramLocked(cfg.Name))
	}
	
	var toStart []*Program
	for _, prog := range progs {
		m.programs[prog.Name] = prog
		for _, process := range prog.Processes {
			m.processes[process.Name] = process
		}
		if prog.Cfg.AutoStart {
			toStart = append(toStart, prog)			
		}
	}
	m.mutex.Unlock()
	
	
	errs := make([]error, len(toStop))
	var wg sync.WaitGroup
	for i, prog := range toStop {
		if prog == nil {continue}
		wg.Go (func() {
			if err := prog.Stop(); err != nil {
				errs[i] = fmt.Errorf("reload: stop %s: %w", prog.Name, err)
			}
		})
	}
	wg.Wait()

	for _, prog := range toStart {
		err := prog.Start()
		if err != nil {errs = append(errs, fmt.Errorf("reload: start %s: %w", prog.Name, err))}		
	}
	m.log.Info("reload: %d added, %d changed, %d removed, %d unchanged", len(diff.Added), len(diff.Changed), len(diff.Removed), len(diff.Unchanged))
	
	return errors.Join(errs...)
	
}

func (m *manager) configsLocked() []config.ProgramConfig {
	var cfgs []config.ProgramConfig
	for _, prog := range m.programs {
		cfgs = append(cfgs, prog.Cfg)
	}
	return cfgs
}


func (m *manager) removeProgramLocked(name string) *Program {
	old, ok := m.programs[name]
	if !ok {
		return nil
	}
	delete(m.programs, name)
	for _, proc := range old.Processes {
		delete(m.processes, proc.Name)
	}
	return old
}