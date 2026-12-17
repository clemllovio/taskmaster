package config

import (
	"slices"
	"cmp"
)

type Diff struct {
	Added     []ProgramConfig // nouveaux programmes (leur config)
	Removed   []string        // programmes disparus (leurs noms)
	Changed   []ProgramConfig // programmes modifiés (leur NOUVELLE config)
	Unchanged []string        // programmes identiques (leurs noms)
}

func ComputeDiff(oldCfgs, newCfgs []ProgramConfig) Diff {
	var diff Diff

	oldCfgsMap := make(map[string]ProgramConfig)
	oldClone := slices.Clone(oldCfgs)
	slices.SortFunc(oldClone, func(a, b ProgramConfig) int {
		return cmp.Compare(a.Name, b.Name)
	})
	newClone := slices.Clone(newCfgs)
	slices.SortFunc(newClone, func(a, b ProgramConfig) int {
		return cmp.Compare(a.Name, b.Name)
	})
	for _, elem := range oldClone {
		oldCfgsMap[elem.Name] = elem
	}
	newCfgsMap := make(map[string]bool)
	for _, elem := range newClone {
		newCfgsMap[elem.Name] = false
	}
	
	for _, elem := range newClone {
		cfg, ok := oldCfgsMap[elem.Name]
		if !ok {diff.Added = append(diff.Added, elem); newCfgsMap[elem.Name] = true; continue}
		if elem.Equal(cfg){diff.Unchanged = append(diff.Unchanged, elem.Name); newCfgsMap[elem.Name] = true; continue}
		if !elem.Equal(cfg){diff.Changed = append(diff.Changed, elem); newCfgsMap[elem.Name] = true; continue}
	}
	for _, name := range oldClone {
		if _, ok := newCfgsMap[name.Name]; !ok {diff.Removed = append(diff.Removed, name.Name)}
	}
	return diff
}