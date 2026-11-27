//go:build !windows

// The installer is Windows-only; this stub keeps `go build ./...` working elsewhere.
package main

import "fmt"

func main() { fmt.Println("BinRAR-Setup runs on Windows only.") }
