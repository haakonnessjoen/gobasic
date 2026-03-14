package main

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"gobasic/codegen"
	"gobasic/interpreter"
	"gobasic/parser"
	"gobasic/terminal"
)

func main() {
	var source string
	var baseDir string
	var termMode bool
	var checkOnly bool
	var generator string
	var outputFile string
	var heapSize int

	// Parse flags and collect file args
	var files []string
	for i := 1; i < len(os.Args); i++ {
		switch os.Args[i] {
		case "-t", "--terminal":
			termMode = true
		case "--check":
			checkOnly = true
		case "-g":
			i++
			if i >= len(os.Args) {
				fmt.Fprintln(os.Stderr, "error: -g requires an argument")
				os.Exit(1)
			}
			generator = os.Args[i]
		case "-o":
			i++
			if i >= len(os.Args) {
				fmt.Fprintln(os.Stderr, "error: -o requires an argument")
				os.Exit(1)
			}
			outputFile = os.Args[i]
		case "-heap":
			i++
			if i >= len(os.Args) {
				fmt.Fprintln(os.Stderr, "error: -heap requires an argument (bytes)")
				os.Exit(1)
			}
			fmt.Sscanf(os.Args[i], "%d", &heapSize)
		default:
			files = append(files, os.Args[i])
		}
	}

	if len(files) > 0 {
		data, err := os.ReadFile(files[0])
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
		source = string(data)
		baseDir = filepath.Dir(files[0])
	} else {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error reading stdin: %v\n", err)
			os.Exit(1)
		}
		source = string(data)
		baseDir, _ = os.Getwd()
	}

	// Preprocess %INCLUDE directives
	source, err := parser.Preprocess(source, baseDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "preprocess error: %v\n", err)
		os.Exit(1)
	}

	// Open /dev/tty for INPUT when source comes from stdin
	var tty *os.File
	if len(files) == 0 {
		tty, _ = os.Open("/dev/tty")
		if tty != nil {
			defer tty.Close()
		}
	}

	// Set up terminal cleanup on Ctrl+C
	var cpmWriter *terminal.CPMWriter
	if termMode {
		cpmWriter = terminal.NewCPMWriter(os.Stdout)
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
		go func() {
			<-sig
			cpmWriter.Reset()
			fmt.Fprintln(os.Stderr)
			os.Exit(1)
		}()
	}

	// Syntax check mode
	if checkOnly {
		_, errors := parser.Parse(source)
		if len(errors) > 0 {
			for _, e := range errors {
				fmt.Fprintf(os.Stderr, "parse error: %s\n", e)
			}
			os.Exit(1)
		}
		return
	}

	// Code generation mode
	if generator != "" {
		program, errors := parser.Parse(source)
		if len(errors) > 0 {
			for _, e := range errors {
				fmt.Fprintf(os.Stderr, "parse error: %s\n", e)
			}
			os.Exit(1)
		}
		switch generator {
		case "darwin-arm64":
			if err := codegen.GenerateDarwinARM64(program, outputFile, heapSize); err != nil {
				fmt.Fprintf(os.Stderr, "codegen error: %v\n", err)
				os.Exit(1)
			}
		default:
			fmt.Fprintf(os.Stderr, "error: unknown generator %q (available: darwin-arm64)\n", generator)
			os.Exit(1)
		}
		return
	}

	// Run loop: handles CHAIN by loading a new program and re-running
	var commonVars map[string]interpreter.Value
	startLine := 0

	for {
		program, errors := parser.Parse(source)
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
		if tty != nil {
			interp.SetInput(tty)
		}
		if cpmWriter != nil {
			interp.SetOutput(cpmWriter)
		}

		// Transfer COMMON variables from previous CHAIN
		if commonVars != nil {
			interp.SetVars(commonVars)
		}
		if startLine > 0 {
			if !interp.SetStartLine(startLine) {
				fmt.Fprintf(os.Stderr, "CHAIN: line %d not found\n", startLine)
				os.Exit(1)
			}
		}

		err := interp.Run()
		if err == nil {
			if cpmWriter != nil {
				cpmWriter.Reset()
			}
			break
		}

		// Check if it's a CHAIN signal
		if chain, ok := err.(*interpreter.ChainSignal); ok {
			filename := chain.Filename
			if !filepath.IsAbs(filename) {
				filename = filepath.Join(baseDir, filename)
			}
			data, err := os.ReadFile(filename)
			if err != nil {
				fmt.Fprintf(os.Stderr, "CHAIN error: %v\n", err)
				os.Exit(1)
			}
			source, err = parser.Preprocess(string(data), filepath.Dir(filename))
			if err != nil {
				fmt.Fprintf(os.Stderr, "preprocess error: %v\n", err)
				os.Exit(1)
			}
			baseDir = filepath.Dir(filename)
			commonVars = chain.CommonVars
			startLine = chain.LineNum
			continue
		}

		if cpmWriter != nil {
			cpmWriter.Reset()
		}
		fmt.Fprintf(os.Stderr, "runtime error: %v\n", err)
		os.Exit(1)
	}
}
