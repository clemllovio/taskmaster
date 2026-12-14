package main

import (
	"taskmaster/config"
)

// var cmd string = `a 'b' "c" \d`

func main() {
	config.DebugLoad("taskmaster.yaml")
}
