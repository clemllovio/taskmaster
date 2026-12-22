package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"os"
	"go.yaml.in/yaml/v3"
	// "golang.org/x/tools/go/analysis/passes/nilfunc"
)

func ParseAll(data []byte) (cfgs []ProgramConfig, errs []error, fatal error) {
	var fileconf fileConfig
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	
	if err := dec.Decode(&fileconf); err != nil {
		if errors.Is(err, io.EOF) {return nil, nil, errors.New("configuration file is empty")}
		return nil, nil, fmt.Errorf("parse: %w", err)
	}
	
	if len(fileconf.Programs) == 0 {
		return nil, nil, errors.New("configuration file must contain at least one program")
	}
	
	for _, name := range slices.Sorted(maps.Keys(fileconf.Programs)) {
		if name == "" {
			errs = append(errs, errors.New("the program should have a name"))
		}

		conf := fileconf.Programs[name].toConfig(name)
		if err := conf.Validate(); err != nil {
			errs = append(errs, err)
		} else {cfgs = append(cfgs, conf)}
	}

	return cfgs, errs, nil
}

func Parse(data []byte) ([]ProgramConfig, error) {
	cfgs, errs, fatal := ParseAll(data)
	if fatal != nil {
		return nil, fatal
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return cfgs, nil
}

func LoadAll(path string) ([]ProgramConfig, []error, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("load config: %w", err)
	}
	c, errs, fatal := ParseAll(b)
	if fatal != nil {
		return nil, nil, fmt.Errorf("%s: \n%w", path, fatal)
	}
	return c, errs, nil
}

func Load(path string) ([]ProgramConfig, error) {
	cfgs, errs, fatal := LoadAll(path)
	if fatal != nil {
		return nil, fatal
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return cfgs, nil
}