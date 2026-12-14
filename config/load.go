package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	// "os"
	"go.yaml.in/yaml/v3"
	// "golang.org/x/tools/go/analysis/passes/nilfunc"
)



func Parse(data []byte) ([]ProgramConfig, error) {
	var fileconf fileConfig
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	
	if err := dec.Decode(&fileconf); err != nil {
		if errors.Is(err, io.EOF) {return nil, errors.New("configuration file is empty")}
		return nil, fmt.Errorf("parse: %w", err)
	}
	
	if len(fileconf.Programs) == 0 {
		return nil, errors.New("configuration file must contain at least one program")
	}
	
	names := slices.Sorted(maps.Keys(fileconf.Programs))
	var cfgs []ProgramConfig
	var errs []error
	for _, name := range names {
		if name == "" {
			errs = append(errs, errors.New("the program should have a name"))
		}
		conf := fileconf.Programs[name].toConfig(name)
		if err := conf.Validate(); err != nil {
			errs = append(errs, err)
		} else {cfgs = append(cfgs, conf)}
	}
	if len(errs) > 0 {return nil, errors.Join(errs...)}
	return cfgs, nil
}

func Load(path string) ([]ProgramConfig, error) {

	// if b, err := os.ReadFile(path); err != nil {
	// 	if err != nil {
	// 		return nil, errors.New("")
	// 	}
	// }
	
	return nil, errors.New("not implemented")
}