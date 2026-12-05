package main

import (
	"fmt"
	"os"
)

var version = "dev"

func versionLine() string {
	return "tgc " + version
}

func main() {
	_, err := fmt.Fprintln(os.Stdout, versionLine())
	if err != nil {
		os.Exit(1)
	}
}
