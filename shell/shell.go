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
}

func New(mgr manager.Manager, in io.Reader, out io.Writer) *Shell {
	s := &Shell{mgr: mgr, in: in, out: out}
	s.commands = map[string]command{
		"status": {help: "show the state of all processes", run: s.cmdStatus},
		"help":   {help: "list the available commands", run: s.cmdHelp},
		"exit":   {help: "quit taskmaster", run: s.cmdExit}}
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