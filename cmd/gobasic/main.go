package main

import (
	"fmt"
	"io"
	"os"

	"gobasic/interpreter"
	"gobasic/parser"
)

func main() {
	var source []byte
	var err error

	if len(os.Args) > 1 {
		source, err = os.ReadFile(os.Args[1])
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	} else {
		source, err = io.ReadAll(os.Stdin)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error reading stdin: %v\n", err)
			os.Exit(1)
		}
	}

	program, errors := parser.Parse(string(source))
	if len(errors) > 0 {
		for _, e := range errors {
			fmt.Fprintf(os.Stderr, "parse error: %s\n", e)
		}
		os.Exit(1)
	}
	if program == nil {
		fmt.Fprintln(os.Stderr, "parse error: no program produced")
		os.Exit(1)
	}

	interp := interpreter.New(program)

	// If source was read from stdin, INPUT needs a separate reader.
	// Try /dev/tty for interactive input.
	if len(os.Args) <= 1 {
		tty, err := os.Open("/dev/tty")
		if err == nil {
			defer tty.Close()
			interp.SetInput(tty)
		}
	}

	if err := interp.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "runtime error: %v\n", err)
		os.Exit(1)
	}
}
