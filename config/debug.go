package config

import (
	"fmt"
	"os"
	"go.yaml.in/yaml/v3"
)

func DebugLoad(path string) {
	f, err := os.Open(path)
	if err != nil {
		fmt.Printf("Error opening %s", path)
		return
	}
	defer f.Close()

	dec := yaml.NewDecoder(f)
	dec.KnownFields(true)
	var fc fileConfig
	if err := dec.Decode(&fc); err != nil {
		fmt.Printf("Bugg decode")
		return
	}
	for name, raw := range fc.Programs {
		fmt.Printf("%+v\n\n", raw.toConfig(name))
	}
	fmt.Printf("Len programs %d\n", len(fc.Programs))
	fmt.Printf("Numprocs de vogsphere nil ? %v\n", fc.Programs["vogsphere"].NumProcs == nil)
	fmt.Printf("Numorocs de nginx = 1 %v\n", *fc.Programs["nginx"].NumProcs)
	fmt.Printf("Umask ngnix %v\n", *fc.Programs["nginx"].Umask)
}