package main

import (
	"context"
	_ "embed"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"bxtr/internal/revision"
)

// Pass shell words directly instead of re-evaluating the command line with
// eval or Invoke-Expression. PowerShell also needs to filter partial words.
//
//go:embed completions/bxtr.bash
var bashCompletion string

//go:embed completions/bxtr.ps1
var powershellCompletion string

//go:embed completions/bxtr.zsh
var zshCompletion string

//go:embed completions/bxtr.fish
var fishCompletion string

func configureCompletion(cmd *cli.Command) {
	cmd.Hidden = false
	cmd.Usage = "Print a shell completion script"
	cmd.Description = `Add the matching line to your shell's startup file.

Bash         eval "$(bxtr completion bash)"
Zsh          source <(bxtr completion zsh)  # after compinit
Fish         bxtr completion fish | source
PowerShell   Invoke-Expression (bxtr completion pwsh | Out-String)`
	cmd.HideHelpCommand = true
	for _, shell := range cmd.Commands {
		shell.Action = func(_ context.Context, c *cli.Command) error {
			if c.Args().Present() {
				return fmt.Errorf("usage: %s", c.FullName())
			}
			scripts := map[string]string{
				"bash": bashCompletion, "pwsh": powershellCompletion,
				"zsh": zshCompletion, "fish": fishCompletion,
			}
			_, err := io.WriteString(c.Writer, scripts[c.Name])
			return err
		}
	}
}

func completePlugins(ctx context.Context, cmd *cli.Command) {
	if cmd.Args().Present() {
		cli.DefaultCompleteWithFlags(ctx, cmd)
		return
	}
	a, err := settings()
	if err != nil {
		return
	}
	// A slow or unfinished declaration should not hold up the shell.
	ctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	_, ps, err := a.readList(ctx)
	if err != nil {
		return
	}
	for _, p := range ps {
		if cmd.Name == "install" && len(p.Tools) == 0 {
			continue
		}
		if _, err := fmt.Fprintln(cmd.Writer, p.Source); err != nil {
			return
		}
	}
}

// The shell protocol uses newlines and colons as delimiters. Only offer
// names that can be inserted as a single unquoted word in every shell.
var scriptWord = regexp.MustCompile(`^[a-zA-Z0-9_./+-]+$`)

func completeScripts(ctx context.Context, cmd *cli.Command) {
	args := cmd.Args()
	if args.Len() >= 2 {
		return
	}
	if strings.HasPrefix(args.First(), "-") {
		cli.DefaultCompleteWithFlags(ctx, cmd)
		return
	}
	a, err := settings()
	if err != nil {
		return
	}
	scripts, err := a.activeScripts()
	if err != nil {
		return
	}
	var choices []string
	if args.Present() {
		for name := range scripts[strings.ToLower(args.First())] {
			if scriptWord.MatchString(name) {
				choices = append(choices, name)
			}
		}
	} else {
		for repo, names := range scripts {
			if len(names) > 0 && revision.ValidSource(repo) {
				choices = append(choices, repo)
			}
		}
	}
	sort.Strings(choices)
	for _, choice := range choices {
		if _, err := fmt.Fprintln(cmd.Writer, choice); err != nil {
			return
		}
	}
}
