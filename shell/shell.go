package shell

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"text/tabwriter"
	"time"
	"os"
	"github.com/chzyer/readline"

	"taskmaster/manager"
)

var errExit = errors.New("exit")

type command struct {
	help string
	run  func(args []string) error
}

type Shell struct {
	mgr manager.Manager
	out	io.Writer
	commands map[string]command
	rl       *readline.Instance
	reload func() error
	color bool

}

func New(mgr manager.Manager) *Shell {
	s := &Shell{mgr: mgr, out: os.Stdout}
	s.commands = map[string]command{
		"status": {help: "show the state of all processes", run: s.cmdStatus},
		"help":   {help: "list the available commands", run: s.cmdHelp},
		"exit":   {help: "quit taskmaster", run: s.cmdExit},
		"start":  {help: "start a program or process", run: s.cmdStart},
		"stop":	  {help: "stop a program or process", run: s.cmdStop},
		"reload": {help: "reload changed configs", run: s.cmdReload},
		"restart":{help: "restart a program or process", run: s.cmdRestart}}	
	return s
}

// history duplicate ?
func (s *Shell) Run() error {
	rl, err := readline.NewEx(&readline.Config{
		Prompt:			 "\x1b[1m\x1b[32mtaskmaster> \x1b[0m",
		HistoryFile:	 ".taskmaster_history",
		HistoryLimit:    500,
		InterruptPrompt: "^C",
		EOFPrompt:       "exit",
		AutoComplete: 	 &Completer{s: s},
	})
	if err != nil {
		return err
	}
	s.rl = rl
	defer rl.Close()

	s.out = rl.Stdout()

	_, noColor := os.LookupEnv("NO_COLOR")
	s.color = !noColor && readline.IsTerminal(int(os.Stdout.Fd()))

	for {
		line, err := rl.Readline()
		if err != nil {
			if errors.Is(err, readline.ErrInterrupt) {
				continue
			}
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		
		l := strings.Fields(line)
		if len(l) == 0 {
			continue
		}
		name := l[0]
		args := l[1:]

		cmd, ok := s.commands[name]
		if !ok {
			fmt.Fprintf(s.out, "unknown command %q (type \"help\" for the list)\n", name)
			continue
		}
		if err := cmd.run(args); err != nil {
			if errors.Is(err, errExit) {
				return nil
			}
			fmt.Fprintf(s.out, "%s\n", err)
		}
	}
}

func colorState(state manager.State) string {
	padded := fmt.Sprintf("%-8s", state)

	var code string
	switch state {
	case manager.Running:
		code = "32"
	case manager.Starting, manager.Backoff, manager.Stopping:
		code = "33"
	case manager.Fatal:
		code = "31"
	case manager.Stopped, manager.Exited:
		code = "90"
	default:
		return padded
	}

	return "\x1b[" + code + "m" + padded + "\x1b[0m"
}

func (s *Shell) cmdStatus(args []string) error {
	var	names []string
	if len(args) != 0 {
		var err error
		names, err = s.resolveNames("status", args)
		if err != nil {
			return err
		}
	} else {
		names = []string{"all"}
	}

	list, statusErr := s.mgr.Status(names)

	w := tabwriter.NewWriter(s.out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tSTATE\tDESC")
	for _, p := range list {
		desc := ""
		if p.State == manager.Running {
			desc = fmt.Sprintf("pid %d, uptime %s", p.PID, formatUptime(p.Uptime))
		}
		state := fmt.Sprintf("%-8s", p.State)
		if s.color {
			state = colorState(p.State)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", p.Name, state, desc)
	} 
	if err := w.Flush(); err != nil {
		return err
	}
	return statusErr
}

func formatUptime(d time.Duration) string { 
	return fmt.Sprintf("%d:%02d:%02d", int(d.Hours()), int(d.Minutes()) % 60, int(d.Seconds()) % 60)
}


func (s *Shell) cmdHelp(args []string) error   {
	if len(args) != 0 {
		return errors.New("usage: help")
	}
	names := slices.Sorted(maps.Keys(s.commands))
	w := tabwriter.NewWriter(s.out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tHELP")
	for _, name := range names {
		fmt.Fprintf(w, "%s\t%s\n", name, s.commands[name].help)
	}
	w.Flush()
	return nil
}

func (s *Shell) cmdExit(args []string) error   {
	if len(args) != 0 {
		return errors.New("usage: exit")
	}

	return errExit
}

func (s *Shell) resolveNames(cmd string, args []string) ([]string, error) {
	if len(args) == 0 && cmd != "status" {
		return nil, fmt.Errorf("usage: %s <name>... | <program>:* | all", cmd)
	}
	
	var names []string
	seen := make(map[string]bool)
	for _, arg := range args {
		if !seen[arg] {
			seen[arg] = true
			names = append(names, arg)
		} 
	}
	return names, nil
}

func (s *Shell) apply(names []string, action func([]string) error, okMsg string) {
	for _, name := range names {
		if err := action([]string{name}); err != nil {
			fmt.Fprintf(s.out, "%s: ERROR (%s)\n", name, describe(err))
		} else {
			fmt.Fprintf(s.out, "%s: %s\n", name, okMsg)
		}
	}
}

func describe(err error) string {
	switch {
	case errors.Is(err, manager.ErrAlreadyRunning):
		return "already started"
	case errors.Is(err, manager.ErrStopping):
		return "stopping, try again in a moment"
	case errors.Is(err, manager.ErrNotRunning):
		return "not running"
	case errors.Is(err, manager.ErrNoSuchProgram):
		return "no such program"
	case errors.Is(err, manager.ErrNoSuchProcess):
		return "no such process"
	default:
		return err.Error()
	}
}

func (s *Shell) cmdStart(args []string) error   {
	cmds, err := s.resolveNames("start", args)
	if err != nil {
		return err
	}
	s.apply(cmds, s.mgr.Start, "started")
	return nil
}

func (s *Shell) cmdRestart(args []string) error   {
	cmds, err := s.resolveNames("restart", args)
	if err != nil {
		return err
	}
	s.apply(cmds, s.mgr.Restart, "restarted")
	return nil
}

func (s *Shell) cmdStop(args []string) error   {
	cmds, err := s.resolveNames("stop", args)
	if err != nil {
		return err
	}
	s.apply(cmds, s.mgr.Stop, "stopped")
	return nil
}

func (s *Shell) cmdReload(args []string) error   {
	if len(args) != 0 {
		return errors.New("usage: reload")
	}
	if s.reload == nil {
		return errors.New("reload function undefined")
	}
	if err := s.reload(); err != nil {fmt.Fprintf(s.out, "reload: ERROR (%s)\n", describe(err)); return nil}
	fmt.Fprintf(s.out, "configuration reloaded\n")
	return nil
}

func (s *Shell) Close() {
	if s.rl != nil {
		s.rl.Close()
	}
}