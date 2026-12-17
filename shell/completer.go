package shell

import (
	"strings"
	"slices"
	"maps"
)

type Completer struct {
	s	*Shell
}

var takesNames = map[string]bool{"start": true, "stop": true, "restart": true}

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
	seen := map[string]bool{}

	for _, p := range s.mgr.Status() {
		names = append(names, p.Name)

		if i := strings.LastIndex(p.Name, "_"); i > 0 {
			group := p.Name[:i] + ":*"
			if !seen[group] {
				seen[group] = true
				names = append(names, group)
			}
		}
	}
	return names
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