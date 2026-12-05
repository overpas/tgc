package main

import "fmt"

var version = "dev"

func versionLine() string {
	return "tgc " + version
}

func main() {
	fmt.Println(versionLine())
}
