// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const openAPIDefaultFile = "docs/api/openapi.json"

type openAPIMode int

const (
	openAPIPrint openAPIMode = iota
	openAPIWrite
	openAPICheck
	openAPIHelp
)

type openAPIFlags struct {
	mode openAPIMode
	out  string
}

func parseOpenAPIArgs(args []string) (openAPIFlags, bool) {
	flags := openAPIFlags{mode: openAPIPrint, out: openAPIDefaultFile}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--write":
			flags.mode = openAPIWrite
		case "--check":
			flags.mode = openAPICheck
		case "--out":
			if i+1 >= len(args) {
				errorf("--out needs a path (usage: bloud openapi [--write | --check] [--out FILE])")
				return openAPIFlags{}, false
			}
			i++
			flags.out = args[i]
		case "--help", "-h":
			flags.mode = openAPIHelp
		default:
			errorf("Unknown flag %q (usage: bloud openapi [--write | --check] [--out FILE])", args[i])
			return openAPIFlags{}, false
		}
	}
	return flags, true
}

func cmdOpenAPI(args []string) int {
	flags, ok := parseOpenAPIArgs(args)
	if !ok {
		return 1
	}
	if flags.mode == openAPIHelp {
		printOpenAPIUsage()
		return 0
	}
	root, err := getProjectRoot()
	if err != nil {
		errorf("Could not find project root: %v", err)
		return 1
	}
	out := flags.out
	if !filepath.IsAbs(out) {
		out = filepath.Join(root, out)
	}
	cmdArgs := []string{
		"run",
		"-tags", "containers_image_openpgp,exclude_graphdriver_btrfs",
		"./cmd/openapi",
		"--out", out,
	}
	switch flags.mode {
	case openAPIWrite:
		cmdArgs = append(cmdArgs, "--write")
	case openAPICheck:
		cmdArgs = append(cmdArgs, "--check")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", cmdArgs...)
	cmd.Dir = filepath.Join(root, "services", "host-agent")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			errorf("openapi generation timed out")
		}
		return 1
	}
	return 0
}

func printOpenAPIUsage() {
	fmt.Println("Usage: bloud openapi [--write | --check] [--out FILE]")
	fmt.Println()
	fmt.Println("  (no flags)   Print the generated OpenAPI 3.1 document")
	fmt.Println("  --write      Write the document to the output file")
	fmt.Println("  --check      Exit 1 when the output file is stale (the PR-time gate)")
	fmt.Println("  --out        File to write or check (default: " + openAPIDefaultFile + ")")
}
