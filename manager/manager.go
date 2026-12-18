package manager

import (
	"errors"
	"fmt"
	"sort"
	"sync"

	"taskmaster/config"
	"taskmaster/logger"
)

type Manager interface {
	Status() []ProcessStatus
	Start(names []string) error
	Stop(names []string) error
	Restart(names []string) error
	Reload(configs []config.ProgramConfig) error
	Shutdown() error
	AutoStart() error
	Programs() []string
}

type manager struct {
	mutex    		sync.Mutex
	programs 		map[string]*Program
	processes		map[string]*Process
	shuttingDown	bool
	log          	*logger.Logger
	shutdownErr  error
	done			chan struct{}
}

func New(cfgs []config.ProgramConfig, log *logger.Logger) (Manager, error) {
	m := &manager{
		programs:	make(map[string]*Program, len(cfgs)), 
		processes: 	make(map[string]*Process, len(cfgs)),
		log:       	log,
		done: 		make(chan struct{}),
	}

	for _, cfg := range cfgs {
		prog, err := newProgram(cfg.Name, cfg, log)
		if err != nil {
			return nil, err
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
	m.log.Info("start requested: %q", names)

	m.mutex.Lock()
    if m.shuttingDown {
        m.mutex.Unlock()
        return errors.New("taskmaster shutting down")
    }
    m.mutex.Unlock()

    targets, errs := m.getTargets(names) 

    for _, t := range targets {
		err := t.process.Start()
        if errors.Is(err, ErrAlreadyRunning) && !t.explicit {
            continue
        }
        if err != nil {
            errs = append(errs, fmt.Errorf("%s: %w", t.process.Name, err))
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
	m.log.Info("stop requested: %q", names)
	
    targets, errs := m.getTargets(names) 

	stopErrs := make([]error, len(targets))

	var wg sync.WaitGroup
    for i, t := range targets {
        wg.Go(func() {
			err := t.process.Stop()
			if errors.Is(err, ErrNotRunning) && !t.explicit {
				err = nil
			}
			if err != nil {
				err = fmt.Errorf("%s: %w", t.process.Name, err)
			}
			stopErrs[i] = err
        })
    }

    wg.Wait()

    return errors.Join(append(errs, stopErrs...)...)
}

func (m *manager) Shutdown() error { 
	m.mutex.Lock()
	
	if m.shuttingDown {
        m.mutex.Unlock()
		<-m.done
        return m.shutdownErr
    }
    m.shuttingDown = true

    names := make([]string, 0, len(m.programs))
    for name := range m.programs {
        names = append(names, name)
    }
    sort.Strings(names)

    programs := make([]*Program, len(names))
    for i, name := range names {
        programs[i] = m.programs[name]
    }
	
	m.mutex.Unlock()

	m.log.Info("shutdown: stopping %d program(s)", len(programs))

	errs := make([]error, len(programs))
	var wg sync.WaitGroup
	for i, prog := range programs {
		wg.Go (func() {
			if err := prog.Stop(); err != nil {
				errs[i] = fmt.Errorf("shutdown %s: %w", names[i], err)
			}
		})
	}
	wg.Wait()

	err := errors.Join(errs...)
	m.shutdownErr = err
	
	close(m.done)
	return err
}

func (m *manager) Restart(names []string) error {
	m.log.Info("restart requested: %q", names)

    m.mutex.Lock()
	if m.shuttingDown {
		m.mutex.Unlock()
		return errors.New("taskmaster shutting down")
	}
	m.mutex.Unlock()
	
	targets, errs := m.getTargets(names)
	
	var wg sync.WaitGroup

	erro := make([]error, len(targets))
	for index, targ := range targets {
		wg.Go(func(){
			if err := targ.process.Stop(); err != nil && !errors.Is(err, ErrNotRunning) {
				if err != ErrNotRunning {erro[index] = fmt.Errorf("%s: %w", targ.process.Name, err); return}}
			if err := targ.process.Start(); err != nil {erro[index] = fmt.Errorf("%s: %w", targ.process.Name, err)}
		})
	}
	wg.Wait()
	errs = append(errs, erro...)
    return errors.Join(errs...)
}

func (m *manager) Programs() []string {
	m.mutex.Lock()
	defer m.mutex.Unlock()

	names := make([]string, 0, len(m.programs))
	for name := range m.programs {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

//Penser a reordonner les map pour le reload
func (m *manager) Reload(cfgs []config.ProgramConfig) error { return errors.New("not implemented") }
