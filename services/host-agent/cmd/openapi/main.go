// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/bloud-os/bloud/services/host-agent/internal/api"
)

const (
	modePrint = iota
	modeWrite
	modeCheck
)

func main() {
	os.Exit(run())
}

func run() int {
	write := flag.Bool("write", false, "write the document to the output file")
	check := flag.Bool("check", false, "fail when the output file differs from a fresh generation")
	out := flag.String("out", "docs/api/openapi.json", "output file")
	flag.Parse()
	if *write && *check {
		fmt.Fprintln(os.Stderr, "openapi: --write and --check are mutually exclusive")
		return 2
	}
	doc, err := api.OpenAPIDocument()
	if err != nil {
		fmt.Fprintf(os.Stderr, "openapi: generate: %v\n", err)
		return 1
	}
	mode := modePrint
	if *write {
		mode = modeWrite
	}
	if *check {
		mode = modeCheck
	}
	return emit(doc, mode, *out)
}

func emit(doc []byte, mode int, out string) int {
	switch mode {
	case modeWrite:
		return writeDocument(doc, out)
	case modeCheck:
		return checkDocument(doc, out)
	default:
		_, err := os.Stdout.Write(doc)
		if err != nil {
			fmt.Fprintf(os.Stderr, "openapi: write stdout: %v\n", err)
			return 1
		}
		return 0
	}
}

func writeDocument(doc []byte, out string) int {
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "openapi: create output directory: %v\n", err)
		return 1
	}
	if err := os.WriteFile(out, doc, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "openapi: write %s: %v\n", out, err)
		return 1
	}
	return 0
}

func checkDocument(doc []byte, out string) int {
	committed, err := os.ReadFile(out)
	if err != nil {
		fmt.Fprintf(os.Stderr, "openapi: read %s: %v (run ./bloud openapi --write)\n", out, err)
		return 1
	}
	if !bytes.Equal(committed, doc) {
		fmt.Fprintf(os.Stderr, "openapi: %s is stale (run ./bloud openapi --write)\n", out)
		return 1
	}
	return 0
}
