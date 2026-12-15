package manager

import "time"

type State string

const (
	Stopped  State = "STOPPED"
	Starting State = "STARTING"
	Running  State = "RUNNING"
	Backoff  State = "BACKOFF"
	Stopping State = "STOPPING"
	Exited   State = "EXITED"
	Fatal    State = "FATAL"
)

type ProcessStatus struct {
	Name   string
	State  State
	PID    int
	Uptime time.Duration
}

func canTransition(current, next State) bool {
    switch current {
    case Stopped:
        return next == Starting || next == Backoff || next == Fatal

    case Starting:
        return next == Running || next == Backoff || next == Fatal ||
            next == Stopping

    case Running:
        return next == Stopping || next == Exited

    case Backoff:
        return next == Starting || next == Fatal || next == Stopped

    case Stopping:
        return next == Stopped
    
	case Exited:
        return next == Starting || next == Backoff || next == Fatal

    case Fatal:
        return next == Starting || next == Backoff || next == Fatal

    default:
        return false
    }
}

func (p *Process) setStateLocked(nextState State) bool {
	if !canTransition(p.state, nextState) {
		return false
	}

	p.state = nextState
	return true
}