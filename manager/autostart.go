package manager

import (
	"fmt"
	"errors"
	"sort"
)

func (m *manager) AutoStart() error {
	m.mutex.Lock()
	defer m.mutex.Unlock()

	var errs []error

	names := make([]string, 0, len(m.programs))
    for name := range m.programs {
        names = append(names, name)
    }
    sort.Strings(names)

	for _, name := range names {
		prog := m.programs[name]
        if !prog.Cfg.AutoStart {
            continue
        }
		
		
		m.log.Info("autostart: starting program %q", name)
        if err := prog.Start(); err != nil {
            errs = append(errs, fmt.Errorf("autostart %s: %w", name, err))
        }
	}

	return errors.Join(errs...)
}