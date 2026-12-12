package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/urfave/cli/v3"

	"bxtr/internal/plugins"
)

func rootCommand() *cli.Command {
	return &cli.Command{
		Name:  "bxtr",
		Usage: "Baxter for Rex",
		Description: "Edit $XDG_CONFIG_HOME/bxtr/plugins.lua, then run bxtr sync.\n" +
			"bxtr init prints the line to insert in your Rex configuration.",
		ConfigureShellCompletionCommand: configureCompletion,
		// main owns error reporting and propagates child exit codes.
		ExitErrHandler: func(context.Context, *cli.Command, error) {},
		OnUsageError:   func(_ context.Context, _ *cli.Command, err error, _ bool) error { return err },
		Flags: []cli.Flag{
			&cli.BoolFlag{Name: "version", Usage: "Print the Baxter version", Local: true, HideDefault: true, OnlyOnce: true},
		},
		ArgValidator: func(_ context.Context, cmd *cli.Command) error {
			if root := cmd.Root(); root.IsSet("version") && root.Args().Present() {
				return errors.New("usage: bxtr --version")
			}
			return nil
		},
		Action: func(_ context.Context, cmd *cli.Command) error {
			if cmd.Args().Present() {
				return errors.New("invalid command; see bxtr --help")
			}
			if cmd.Bool("version") {
				_, err := fmt.Fprintln(cmd.Writer, "bxtr", buildVersion())
				return err
			}
			return cli.ShowRootCommandHelp(cmd)
		},
		Commands: []*cli.Command{
			{
				Name: "init", Usage: "Print the loader line for your Rex configuration",
				HideHelpCommand: true,
				Action: withApp(0, 0, func(_ context.Context, cmd *cli.Command, a app) error {
					if _, err := fmt.Fprintln(cmd.Writer, loaderLine); err != nil {
						return err
					}
					_, err := fmt.Fprintln(cmd.ErrWriter, "Place this line in", a.config)
					return err
				}),
			},
			{
				Name: "entry", Usage: "Print a plugin declaration", ArgsUsage: "OWNER/REPO",
				HideHelpCommand: true,
				Action: withApp(1, 1, func(_ context.Context, cmd *cli.Command, _ app) error {
					source := cmd.Args().First()
					if !plugins.ValidSource(source) {
						return fmt.Errorf("invalid GitHub repository %q", source)
					}
					_, err := fmt.Fprintf(cmd.Writer, "  { source = %q, tag = %q, module = %q },\n", source, "REPLACE_WITH_TAG", "init.lua")
					return err
				}),
			},
			{
				Name: "sync", Usage: "Install and validate plugins at locked revisions",
				HideHelpCommand: true, Flags: reloadFlags(),
				Action: withApp(0, 0, func(ctx context.Context, cmd *cli.Command, a app) error {
					return a.sync(ctx, false, "", cmd.Bool("reload"))
				}),
			},
			{
				Name: "update", Usage: "Refresh plugin revisions", ArgsUsage: "[OWNER/REPO]",
				HideHelpCommand: true, Flags: reloadFlags(),
				ShellComplete: completePlugins,
				Action: withApp(0, 1, func(ctx context.Context, cmd *cli.Command, a app) error {
					return a.sync(ctx, true, cmd.Args().First(), cmd.Bool("reload"))
				}),
			},
			{
				Name: "tools", Usage: "Manage plugin executables",
				HideHelpCommand: true,
				Action: func(context.Context, *cli.Command) error {
					return errors.New("usage: bxtr tools install [OWNER/REPO]")
				},
				Commands: []*cli.Command{{
					Name: "install", Usage: "Install declared executables with mise", ArgsUsage: "[OWNER/REPO]",
					ShellComplete: completePlugins,
					Action: withApp(0, 1, func(ctx context.Context, cmd *cli.Command, a app) error {
						return a.install(ctx, cmd.Args().First())
					}),
				}},
			},
			{
				Name: "run", Usage: "Run an active plugin script", ArgsUsage: "OWNER/REPO SCRIPT [-- REX_ARGS...]",
				// Script names and Rex arguments can themselves look like flags.
				StopOnNthArg: new(1), HideHelpCommand: true,
				ShellComplete: completeScripts,
				Action: withApp(2, -1, func(_ context.Context, cmd *cli.Command, a app) error {
					return a.store.WithScriptLease(func(lease *os.File) error {
						return a.run(lease, cmd.Args().Slice())
					})
				}),
			},
			{
				Name: "clean", Usage: "Remove unused checkouts and generations",
				HideHelpCommand: true,
				Action: withApp(0, 0, func(_ context.Context, _ *cli.Command, a app) error {
					return a.store.WithLock(a.store.Clean)
				}),
			},
		},
	}
}

func reloadFlags() []cli.Flag {
	return []cli.Flag{&cli.BoolFlag{
		Name: "reload", Usage: "Reload Rex and confirm activation", OnlyOnce: true, HideDefault: true,
	}}
}

// Validate arguments before taking locks or accessing the installation.
func withApp(minArgs, maxArgs int, action func(context.Context, *cli.Command, app) error) cli.ActionFunc {
	return func(ctx context.Context, cmd *cli.Command) error {
		if n := cmd.Args().Len(); n < minArgs || (maxArgs >= 0 && n > maxArgs) {
			return fmt.Errorf("unexpected arguments; see %s --help", cmd.FullName())
		}
		a, err := settings()
		if err != nil {
			return err
		}
		return action(ctx, cmd, a)
	}
}

// Only shell requests opt into urfave's trailing marker protocol. In a
// normal invocation the same string may be a literal argument for Rex.
func runCommand(ctx context.Context, cmd *cli.Command, args []string) error {
	if len(args) > 0 && args[0] == "__complete" {
		cmd.EnableShellCompletion = true
		args = append(args[1:], "--generate-shell-completion")
	}
	return cmd.Run(ctx, append([]string{"bxtr"}, args...))
}
