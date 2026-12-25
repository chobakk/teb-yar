//go:build !js

// Command preview writes the sample database of the online preview.
package main

import (
	"log"
	"os"

	"tebyar/internal/core"
	"tebyar/internal/demo"
	"tebyar/internal/modules"
)

func main() {
	core.HashIterations = 1000 // public sample password, checked in the browser
	os.Remove(os.Args[1])
	a, err := core.Open(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	defer a.Close()
	modules.RegisterAll(a)
	if err := demo.Full(a); err != nil {
		log.Fatal(err)
	}
}
