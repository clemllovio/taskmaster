package manager

import (
	"errors"
	"fmt"

	"taskmaster/config"
	"taskmaster/logger"
)

type Program struct {
	Name      string
	Cfg       config.ProgramConfig
	Processes []*Process
	log        *logger.Logger
}

func newProgram(name string, cfg config.ProgramConfig, log *logger.Logger) (*Program, error) {
	processes, err := newProcesses(name, cfg, log)
	if err != nil {
		return nil, fmt.Errorf("program %q: %w", name, err)
	}

	return &Program{
		Name:      name,
		Cfg:       cfg,
		Processes: processes,
		log:	   log,
	}, nil
}

func (p *Program) Start() error {
	var errs []error

	for _, proc := range p.Processes {
		if err := proc.Start(); err != nil && !errors.Is(err, ErrAlreadyRunning){
			errs = append(errs, fmt.Errorf("%s: %w", proc.Name, err))
		}
	}

	return errors.Join(errs...)
}

func (p *Program) Status() []ProcessStatus {
	statuses := make([]ProcessStatus, 0, len(p.Processes))

	for _, proc := range p.Processes {
		statuses = append(statuses, proc.Status())
	}

	return statuses
}

func (p *Program) Stop() error {
	var errs []error

	for _, proc := range p.Processes {
		if err := proc.Stop(); err != nil && !errors.Is(err, ErrNotRunning) {
			errs = append(errs, fmt.Errorf("%s: %w", proc.Name, err))
		}
	}

	return errors.Join(errs...)
}
