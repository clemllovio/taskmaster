package manager

import (
	"errors"
	"fmt"

	"taskmaster/config"
)

type Program struct {
	Name      string
	Cfg       config.ProgramConfig
	Processes []*Process
}

func newProgram(name string, cfg config.ProgramConfig) *Program {
	return &Program{
		Name:      name,
		Cfg:       cfg,
		Processes: newProcesses(name, cfg),
	}
}

func (p *Program) Start() error {
	var errs []error

	for _, proc := range p.Processes {
		if err := proc.Start(); err != nil {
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
