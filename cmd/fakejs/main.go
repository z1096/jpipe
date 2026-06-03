// fakejs is a fake JumpServer used in integration tests. It mimics the
// "print menu prompt → read asset name → drop into a real shell" handshake
// so the jpipe session state machine can be exercised hermetically.
//
// Usage from a test:
//
//	path/to/fakejs <menu_prompt>
//
// Example:
//
//	path/to/fakejs "Opt> "
package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
)

func main() {
	prompt := "Opt> "
	if len(os.Args) > 1 {
		prompt = os.Args[1]
	}

	// 1) Print the menu prompt and wait for the asset name on a single line.
	fmt.Fprint(os.Stdout, prompt)
	scanner := bufio.NewScanner(os.Stdin)
	if !scanner.Scan() {
		fmt.Fprintln(os.Stderr, "fakejs: EOF before asset name")
		os.Exit(1)
	}
	asset := scanner.Text()

	// 2) Print a banner that looks like a real ssh login.
	fmt.Fprintf(os.Stdout, "Last login: from fakejs (asset=%s)\r\n", asset)

	// 3) Exec a clean shell. PATH is inherited; we pass --norc so the user's
	// real bashrc doesn't leak into tests.
	sh := "/bin/bash"
	args := []string{"--norc", "-i"}
	if _, err := exec.LookPath(sh); err != nil {
		sh = "/bin/sh"
		args = []string{"-i"}
	}
	cmd := exec.Command(sh, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		// non-zero exit from sh is normal; pass it through
		if exitErr, ok := err.(*exec.ExitError); ok {
			os.Exit(exitErr.ExitCode())
		}
		fmt.Fprintln(os.Stderr, "fakejs:", err)
		os.Exit(1)
	}
}
