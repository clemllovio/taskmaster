package manager

import (
	"strings"
	"fmt"
	"sort"
)

type target struct {
	process     *Process
	explicit bool
}

func (m *manager) getTargets(names[] string) ([]target, []error) {
	m.mutex.Lock()
	defer m.mutex.Unlock()

	var targets []target
	var errs	[]error
	seen := make(map[string]int)

	add := func(p *Process, explicit bool) {
		if i, ok := seen[p.Name]; ok {
			if explicit {
				targets[i].explicit = true
			}
			return
		}
		seen[p.Name] = len(targets)
		targets = append(targets, target{process: p, explicit: explicit})
	}

	for _, name := range names {
		switch {
		case name == "all":
			progNames := make([]string, 0, len(m.programs))
			for progName := range m.programs {
				progNames = append(progNames, progName)
			}
			sort.Strings(progNames)
			for _, progName := range progNames {
				for _, process := range m.programs[progName].Processes {
					add(process, false)
				}
			}
		case strings.HasSuffix(name, ":*") :
			progName := strings.TrimSuffix(name, ":*")
            prog, ok := m.programs[progName]
			if !ok {
                errs = append(errs, fmt.Errorf("%w: %q", ErrNoSuchProgram, progName))
                continue
            }
			for _, process := range prog.Processes {
				add(process, false)
			}
		default:
			process, ok := m.processes[name]
			if !ok {
            	errs = append(errs, fmt.Errorf("%w: %q", ErrNoSuchProcess, name))
            	continue
        	}
			add(process, true)
		}
	}

	return targets, errs
}