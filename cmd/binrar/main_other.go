//go:build !windows

// Command-line front end (used for Linux builds and testing).
package main

import (
	"fmt"

	"github.com/ThisIsOmi/binrar/internal/archive"
	"os"
	"time"
)

func main() {
	if len(os.Args) < 5 || os.Args[len(os.Args)-2] != "-o" {
		fmt.Println("usage: binrar x <archive> -o <dest dir>   |   binrar c <src...> -o <out.zip|.tar.zst|...>")
		os.Exit(2)
	}
	out := os.Args[len(os.Args)-1]
	args := os.Args[2 : len(os.Args)-2]
	j := &archive.Job{Log: func(s string) { fmt.Println(s) }, Password: os.Getenv("BINRAR_PASSWORD")}
	stop := make(chan bool)
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(300 * time.Millisecond):
				if j.Total > 0 {
					fmt.Fprintf(os.Stderr, "\r%5.1f%%", 100*float64(j.Done())/float64(j.Total))
				}
			}
		}
	}()
	var err error
	if os.Args[1] == "x" {
		err = j.Extract(args[0], out)
	} else {
		level := archive.LevelMaximum // BINRAR_LEVEL=3 (fast), 6 (normal) or 9 (maximum)
		fmt.Sscan(os.Getenv("BINRAR_LEVEL"), &level)
		err = j.Compress(args, out, level)
	}
	close(stop)
	if err != nil {
		fmt.Println("\nError:", err)
		os.Exit(1)
	}
	fmt.Println("\nDone")
}
