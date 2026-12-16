package manager

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"strings"

	"taskmaster/config"
)

type Manager interface {
	Status() []ProcessStatus
	Start(names []string) error
	Stop(names []string) error
	Restart(names []string) error
	Reload(configs []config.ProgramConfig) error
	Shutdown() error
	AutoStart() error
}

type manager struct {
	mutex    	sync.Mutex
	programs 	map[string]*Program
	processes	map[string]*Process
}

func New(cfgs []config.ProgramConfig) (Manager, error) {
	m := &manager{programs: make(map[string]*Program, len(cfgs)), processes: make(map[string]*Process, len(cfgs))}

	for _, cfg := range cfgs {
		prog, err := newProgram(cfg.Name, cfg)
		if err != nil {
			return nil, fmt.Errorf("program %q: %w", cfg.Name, err)
		}

		m.programs[cfg.Name] = prog

		for _, process := range prog.Processes {
            m.processes[process.Name] = process
        }
	}

	// ordonner les maps
	return m, nil
}

// accept process_name, program_name:* and program_name:all
func (m *manager) Start(names []string) error { 
    m.mutex.Lock()
	defer m.mutex.Unlock()

	var errs []error
    for _, name := range names {
        if strings.HasSuffix(name, ":*") {
            progName := strings.TrimSuffix(name, ":*")
            prog, ok := m.programs[progName]
            if !ok {
                errs = append(errs, fmt.Errorf("unknown program: %q", progName))
                continue
            }
			if err := prog.Start(); err != nil {
				errs = append(errs, err)
			}
            continue
        }

        
        process, ok := m.processes[name]
        if !ok {
            errs = append(errs, fmt.Errorf("unknown process: %q", name))
            continue
        }
        
        if err := process.Start(); err != nil {
				errs = append(errs, err)
		}
    }

    return errors.Join(errs...)
}

func (m *manager) Status() []ProcessStatus {
	m.mutex.Lock()
	defer m.mutex.Unlock()

	var all []ProcessStatus
	for _, prog := range m.programs {
		all = append(all, prog.Status()...)
	}

	sort.Slice(all, func(i, j int) bool { return all[i].Name < all[j].Name })
	return all
}

// accept process_name, program_name:* and program_name:all
func (m *manager) Stop(names []string) error { 
    targets, errs := m.getTargets(names) 

	stopErrs := make([]error, len(targets))

	var wg sync.WaitGroup
    for i, t := range targets {
        wg.Go(func() {
			err := t.process.Stop()
			if errors.Is(err, errNotRunning) && !t.explicit {
				err = nil
			}
			stopErrs[i] = err
        })
    }

    wg.Wait()

    return errors.Join(append(errs, stopErrs...)...)
}

// accept process_name, program_name:* and program_name:all
func (m *manager) Restart(names []string) error             { return errors.New("not implemented") }
//Penser a reordonner les map pour le reload
func (m *manager) Reload(cfgs []config.ProgramConfig) error { return errors.New("not implemented") }
func (m *manager) Shutdown() error                          { return errors.New("not implemented") }
