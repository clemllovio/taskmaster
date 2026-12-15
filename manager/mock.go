package manager

import (
	"slices"
	"time"
	
	"taskmaster/config"
)

type MockManager struct {
	processes []ProcessStatus
	started   time.Time
}

func NewMock() (*MockManager) {
	return &MockManager{
		processes: []ProcessStatus{
			{Name: "cron", State: Fatal},
			{Name: "nginx", State: Running, PID: 1},
			{Name: "worker_0", State: Stopped},
			{Name: "worker_1", State: Stopped},
		},
	}
}

func (m *MockManager) Status() []ProcessStatus {
	return slices.Clone(m.processes)
} 

func (m *MockManager) Start(names []string) error { return nil }

func (m *MockManager) Stop(names []string) error { return nil }

func (m *MockManager) Reload(cfg []config.ProgramConfig) error { return nil }

func (m *MockManager) Restart(names []string) error { return nil }

func (m *MockManager) Shutdown() error { return nil }