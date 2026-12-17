package shell

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"taskmaster/manager"
)

var errExit = errors.New("exit")

type command struct {
	help string
	run  func(args []string) error
}

type Shell struct {
	mgr manager.Manager
	in io.Reader
	out io.Writer
	commands map[string]command
	reload func() error
}

func New(mgr manager.Manager, reload func() error, in io.Reader, out io.Writer) *Shell{
	s := &Shell{mgr: mgr, in: in, out: out, reload: reload}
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

func (s *Shell) Run() error {
	scanner := bufio.NewScanner(s.in)
	for {
		fmt.Fprint(s.out, "taskmaster> ")
		if !scanner.Scan() {
			fmt.Fprintln(s.out)
			break
		}
		l := strings.Fields(scanner.Text())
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
	return scanner.Err()
}

func (s *Shell) cmdStatus(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: status")
	}
	list := s.mgr.Status()
	
	w := tabwriter.NewWriter(s.out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tSTATE\tDESC")
	for _, p := range list {
		desc := ""
		if p.State == manager.Running {
			desc = fmt.Sprintf("pid %d, uptime %s", p.PID, formatUptime(p.Uptime))
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", p.Name, p.State, desc)
	} 
	w.Flush()
	return nil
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
	var names []string
	if len(args) == 0 {
		return nil, fmt.Errorf("usage: %s <name>... | <program>:* | all", cmd)
	}
	
	if slices.Contains(args, "all") {
		processes := s.mgr.Status()
		for _, proc := range processes {
			names = append(names, proc.Name)
		}
		return names, nil
	}
	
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
		case errors.Is(err, manager.ErrAlreadyRunning) :
			return "already started"
		case errors.Is(err, manager.ErrNotRunning) :
			return "not running"
		case errors.Is(err, manager.ErrUnknownProgram) :
			return "no such process"
		default :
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