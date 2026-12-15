package manager

import (
	"time"
)

var backoffDelay = func(retry int) time.Duration {
    return time.Duration(retry) * time.Second
}

func (p *Process) handleStartFailureLocked() {
	p.startRetryCount++
	if p.startRetryCount <= p.Cfg.StartRetries {
		cancel := make(chan struct{})
		p.backoffCancel = cancel
		p.setStateLocked(Backoff)

		delay := backoffDelay(p.startRetryCount)
        go p.backoff(cancel, delay)
	} else {
		p.setStateLocked(Fatal)
	}
}

func (p *Process) backoff(cancel chan struct{}, delay time.Duration) {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-timer.C:
		p.mutex.Lock()
		if p.backoffCancel == cancel && p.state == Backoff {
			p.backoffCancel = nil
			err := p.attemptStartLocked()
			if err != nil {
				//log 
	
			}
		}
		p.mutex.Unlock()
	case <-cancel:
		return
	}
}

func (p *Process) cancelBackoffLocked() {
	if p.backoffCancel != nil {
		close(p.backoffCancel)
		p.backoffCancel = nil
	}
}