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
        return next == Starting

    case Starting:
        return next == Running || next == Backoff || next == Fatal ||
            next == Stopping

    case Running:
        return next == Stopping || next == Exited

    case Backoff:
        return next == Starting ||  next == Stopped

    case Stopping:
        return next == Stopped
    
	case Exited:
        return next == Starting

    case Fatal:
        return next == Starting 

    default:
        return false
    }
}

func (p *Process) setStateLocked(nextState State) bool {
	if !canTransition(p.state, nextState) {
        p.log.Warn("%s: invalid state transition %s -> %s", p.Name, p.state, nextState)
		return false
	}

    p.log.Debug("%s: %s -> %s", p.Name, p.state, nextState)
	p.state = nextState
	return true
}