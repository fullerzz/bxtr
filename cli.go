package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/urfave/cli/v3"

	"bxtr/internal/plugins"
)

func rootCommand() *cli.Command {
	return &cli.Command{
		Name:  "bxtr",
		Usage: "Baxter for Rex",
		Description: "bxtr init prints the line to insert in your Rex configuration.\n" +
			"bxtr add OWNER/REPO declares a plugin in $XDG_CONFIG_HOME/bxtr/plugins.lua and installs it.\n" +
			"After you edit that file yourself, run bxtr sync.",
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
				Name: "add", Usage: "Declare a plugin and install it", ArgsUsage: "OWNER/REPO",
				Description: "Without --tag, --branch, or --commit, Baxter declares the newest release tag,\n" +
					"or the default branch of a repository that has no release tag.\n" +
					"Without --module or --script, it declares the repository's init.lua or lua/*/init.lua.",
				HideHelpCommand: true, DisableSliceFlagSeparator: true,
				Flags: append([]cli.Flag{
					&cli.StringFlag{Name: "tag", Usage: "Pin the plugin to `TAG`", OnlyOnce: true},
					&cli.StringFlag{Name: "branch", Usage: "Track `BRANCH`", OnlyOnce: true},
					&cli.StringFlag{Name: "commit", Usage: "Pin the plugin to the full `HASH`", OnlyOnce: true},
					&cli.StringFlag{Name: "module", Usage: "Load the Lua file at `PATH` in the repository", OnlyOnce: true},
					&cli.StringSliceFlag{Name: "script", Usage: "Expose a Lua file to bxtr run, as `NAME=PATH`"},
					&cli.StringSliceFlag{Name: "tool", Usage: "Declare an executable that mise installs, as `NAME=SPEC`"},
					&cli.StringSliceFlag{Name: "signer", Usage: "Require the workflow that attests a tool, as `NAME=WORKFLOW`"},
				}, reloadFlags()...),
				Action: withApp(1, 1, func(ctx context.Context, cmd *cli.Command, a app) error {
					request, err := addRequest(cmd)
					if err != nil {
						return err
					}
					return a.add(ctx, request)
				}),
			},
			{
				Name: "list", Usage: "List plugins and their revisions in plugins.lua order",
				HideHelpCommand: true,
				Action: withApp(0, 0, func(ctx context.Context, _ *cli.Command, a app) error {
					return a.listPlugins(ctx)
				}),
			},
			{
				Name: "remove", Usage: "Delete a plugin's declaration and uninstall it", ArgsUsage: "OWNER/REPO",
				HideHelpCommand: true, Flags: reloadFlags(),
				ShellComplete: completePlugins,
				Action: withApp(1, 1, func(ctx context.Context, cmd *cli.Command, a app) error {
					return a.remove(ctx, cmd.Args().First(), cmd.Bool("reload"))
				}),
			},
			{
				Name: "sync", Usage: "Install and validate plugins at locked revisions",
				HideHelpCommand: true, Flags: reloadFlags(),
				Action: withApp(0, 0, func(ctx context.Context, cmd *cli.Command, a app) error {
					return a.sync(ctx, cmd.Bool("reload"))
				}),
			},
			{
				Name: "update", Usage: "Check for and install newer plugin revisions", ArgsUsage: "[OWNER/REPO]",
				HideHelpCommand: true,
				Flags: append([]cli.Flag{
					&cli.BoolFlag{Name: "check", Usage: "Report available updates and change nothing", OnlyOnce: true, HideDefault: true},
					&cli.BoolFlag{Name: "latest", Usage: "Move tag declarations to the newest release", OnlyOnce: true, HideDefault: true},
				}, reloadFlags()...),
				ShellComplete: completePlugins,
				Action: withApp(0, 1, func(ctx context.Context, cmd *cli.Command, a app) error {
					if cmd.Bool("check") {
						if cmd.Bool("latest") || cmd.Bool("reload") {
							return errors.New("--check changes nothing; use it without --latest and --reload")
						}
						return a.checkUpdates(ctx, cmd.Args().First())
					}
					return a.update(ctx, cmd.Args().First(), cmd.Bool("latest"), cmd.Bool("reload"))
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
			{
				Name: "doctor", Usage: "Check the configuration and the installation",
				HideHelpCommand: true,
				Action: withApp(0, 0, func(ctx context.Context, _ *cli.Command, a app) error {
					return a.doctor(ctx)
				}),
			},
			{
				Name: "self-update", Usage: "Replace bxtr with the latest release build",
				Description: "Baxter checks the release archive against its checksum, and the executable\n" +
					"against the build provenance that the Release workflow signed.\n" +
					"It installs a release that attaches no signed bundle on its checksum, with a warning.\n" +
					"Set GH_TOKEN or GITHUB_TOKEN to read a private repository.",
				HideHelpCommand: true,
				Flags: []cli.Flag{
					&cli.BoolFlag{Name: "check", Usage: "Report a newer release and change nothing", OnlyOnce: true, HideDefault: true},
				},
				Action: withApp(0, 0, func(ctx context.Context, cmd *cli.Command, a app) error {
					// An interrupt cancels the download and removes the staged build.
					ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
					defer stop()
					own, err := a.ownRelease()
					if err != nil {
						return err
					}
					return a.selfUpdate(ctx, own, cmd.Bool("check"))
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
		a.out = cmd.Writer
		return action(ctx, cmd, a)
	}
}

// addRequest reads the declaration that the flags of bxtr add describe.
func addRequest(cmd *cli.Command) (addition, error) {
	request := addition{source: cmd.Args().First(), module: cmd.String("module"), reload: cmd.Bool("reload")}
	if !plugins.ValidSource(request.source) {
		return request, fmt.Errorf("invalid GitHub repository %q", request.source)
	}
	for _, kind := range []string{"tag", "branch", "commit"} {
		if !cmd.IsSet(kind) {
			continue
		}
		if request.kind != "" {
			return request, errors.New("use only one of --tag, --branch, and --commit")
		}
		request.kind, request.ref = kind, cmd.String(kind)
	}
	for flag, values := range map[string]*map[string]string{"script": &request.scripts, "tool": &request.tools, "signer": &request.signers} {
		for _, pair := range cmd.StringSlice(flag) {
			name, value, found := strings.Cut(pair, "=")
			if _, repeated := (*values)[name]; !found || name == "" || value == "" || repeated {
				return request, fmt.Errorf("--%s %q must be NAME=VALUE with a name used once", flag, pair)
			}
			if *values == nil {
				*values = map[string]string{}
			}
			(*values)[name] = value
		}
	}
	return request, nil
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
