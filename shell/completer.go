package shell

import (
	"strings"
	"slices"
	"maps"

	"taskmaster/manager"
)

type Completer struct {
	s	*Shell
}

var takesNames = map[string]bool{"start": true, "stop": true, "restart": true, "status": true}

func splitLine(line []rune, pos int) (done []string, current string) {
	if pos > len(line) {
		pos = len(line)
	}
	before := string(line[:pos])
	words := strings.Fields(before)

	if len(words) == 0 {
		return nil, ""
	}
	if strings.HasSuffix(before, " ") || strings.HasSuffix(before, "\t") {
		return words, ""
	}
	return words[:len(words)-1], words[len(words)-1]
}

func (s *Shell) getNamesCompleter(string) []string {
	names := []string{"all"}
	statuses, err := s.mgr.Status(names)
	if err != nil {
		return nil
	}

	for _, p := range statuses {
		names = append(names, p.Name)
	}
	for _, prog := range s.mgr.Programs() {
		if countProcesses(statuses, prog) > 1 {
			names = append(names, prog+":*")
		}
	}
	return names
}

func countProcesses(statuses []manager.ProcessStatus, prog string) int {
	n := 0
	for _, p := range statuses {
		if p.Name == prog {
			n++
			continue
		}
		if suffix, ok := strings.CutPrefix(p.Name, prog+"_"); ok && isDigits(suffix) {
			n++
		}
	}
	return n
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func completerCandidates(done []string, current string, commands []string, names []string) []string {
	var candidates []string

	if len(done) == 0 {
		for _, c := range commands {
			if strings.HasPrefix(c, current) {
				candidates = append(candidates, c)
			}
		}
		slices.Sort(candidates)
		return candidates
	}

	if !takesNames[done[0]] {
		return nil
	}

	args := done[1:]
	if slices.Contains(args, "all") {
		return nil
	}
	for _, n := range names {
		if !strings.HasPrefix(n, current) || slices.Contains(args, n) {
			continue
		}
		if n == "all" && len(args) > 0 {
			continue
		}
		candidates = append(candidates, n)
	}
	slices.Sort(candidates)
	return candidates
}

func (c *Completer)Do(line []rune, pos int) (newLine [][]rune, length int) {
	commands := slices.Sorted(maps.Keys(c.s.commands))

	done, current := splitLine(line, pos)
	names := c.s.getNamesCompleter("")

	candidates := completerCandidates(done, current, commands, names)
	if len(candidates) == 0 {
		return nil, 0
	}

	n := len([]rune(current))
	suffixes := make([][]rune, 0, len(candidates))
	for _, cand := range candidates {
		suffix := append([]rune(cand)[n:], ' ')
		suffixes = append(suffixes, suffix)
	}
	return suffixes, n
}