// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"fmt"
	"strings"
)

func cmdInstall(args []string) int {
	if len(args) < 1 {
		errorf("Usage: ./bloud install <app-name>")
		return 1
	}
	return installApp(3000, args[0])
}

func cmdUninstall(args []string) int {
	if len(args) < 1 {
		errorf("Usage: ./bloud uninstall <app-name>")
		return 1
	}
	return uninstallApp(3000, args[0])
}

// appAction is the one POST app action the CLI exposes: install or uninstall.
type appAction struct {
	path      string
	gerund    string
	completed string
	failLabel string
	okCodes   []string
}

var (
	installAction = appAction{
		path: "install", gerund: "Installing", completed: "Successfully installed",
		failLabel: "Install", okCodes: []string{"200", "201", "202"},
	}
	uninstallAction = appAction{
		path: "uninstall", gerund: "Uninstalling", completed: "Successfully uninstalled",
		failLabel: "Uninstall", okCodes: []string{"200", "202"},
	}
)

// installApp calls the host-agent API to install an app
func installApp(apiPort int, appName string) int {
	return runAppAction(apiPort, appName, installAction)
}

// uninstallApp calls the host-agent API to uninstall an app
func uninstallApp(apiPort int, appName string) int {
	return runAppAction(apiPort, appName, uninstallAction)
}

// runAppAction posts one install or uninstall request and prints its response.
func runAppAction(apiPort int, appName string, action appAction) int {
	log(fmt.Sprintf("%s %s...", action.gerund, appName))

	token, err := readAPIToken(context.Background())
	if err != nil {
		errorf("Could not read the host-agent API token: %v", err)
		return 1
	}

	curlCmd := fmt.Sprintf(`curl -s -X POST %s -w "\n%%{http_code}" http://localhost:%d/api/apps/%s/%s`,
		authHeader(token), apiPort, appName, action.path)
	output, err := LocalExec(curlCmd)
	if err != nil {
		errorf("Failed to call %s API: %v", action.path, err)
		return 1
	}

	httpCode, responseBody := splitAPIResponse(output)

	ok := false
	for _, code := range action.okCodes {
		if httpCode == code {
			ok = true
			break
		}
	}
	if !ok {
		errorf("%s failed (HTTP %s): %s", action.failLabel, httpCode, responseBody)
		return 1
	}

	log(fmt.Sprintf("%s %s", action.completed, appName))
	fmt.Println(responseBody)
	return 0
}

// splitAPIResponse reads the http code curl appends as the last line and the
// response body above it, which may be empty or span several lines.
func splitAPIResponse(output string) (string, string) {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	return lines[len(lines)-1], strings.Join(lines[:len(lines)-1], "\n")
}
