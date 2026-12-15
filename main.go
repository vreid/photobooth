package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/urfave/cli/v3"
)

const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

type appExitError struct {
	msg  string
	code int
}

func (e *appExitError) Error() string {
	return e.msg
}

func (e *appExitError) ExitCode() int {
	return e.code
}

func newExitError(msg string, code int) error {
	return &appExitError{msg: msg, code: code}
}

type options struct {
	request          string
	outDir           string
	name             string
	ratio            string
	ref              string
	effort           string
	provider         string
	metadataDir      string
	promptsDir       string
	expression       string
	randomExpression bool
	dryRun           bool
	jsonOutput       bool
	noModifiers      bool
	modifierMin      int
	modifierMax      int
	n                int
}

func main() {
	os.Exit(runMain(os.Args))
}

func runMain(args []string) int {
	if wantsHelp(args) {
		printUsage(os.Stdout, fullHelpRequested())

		return exitOK
	}

	cmd := newCommand(os.Stderr)

	err := cmd.Run(context.Background(), args)
	if err == nil {
		return exitOK
	}

	var exitErr *appExitError
	if errors.As(err, &exitErr) {
		if exitErr.Error() != "" {
			writeLine(os.Stderr, "photobooth: "+exitErr.Error()+"\n")
		}

		return exitErr.ExitCode()
	}

	writeLine(os.Stderr, "photobooth: "+err.Error()+"\n")

	return exitError
}

func newCommand(stderr io.Writer) *cli.Command {
	return &cli.Command{
		Name:            "photobooth",
		Usage:           "Neroka's photo booth",
		UsageText:       `photobooth "me at a beach"`,
		Description:     minimalHelpText,
		HideHelp:        true,
		HideHelpCommand: true,
		Writer:          os.Stdout,
		ErrWriter:       stderr,
		Flags:           buildFlags(),
		Action:          runAction,
	}
}

func wantsHelp(args []string) bool {
	for _, arg := range args[1:] {
		if arg == "--" {
			break
		}

		switch arg {
		case "-h", "--help", "--usage", "-help", "-usage":
			return true
		}
	}

	return false
}

func buildFlags() []cli.Flag {
	return []cli.Flag{
		&cli.StringFlag{Name: "out", Value: ".", Usage: "output directory"},
		&cli.StringFlag{Name: "name", Usage: "base filename"},
		&cli.StringFlag{Name: "ratio", Usage: "aspect ratio override"},
		&cli.StringFlag{Name: "ref", Usage: "comma-separated embedded ref ids"},
		&cli.StringFlag{Name: "effort", Value: defaultEffort, Usage: "prompt model reasoning effort: low, high, max"},
		&cli.StringFlag{Name: "provider", Value: defaultProvider, Usage: "image endpoint: nanogpt, nanogpt-legacy"},
		&cli.StringFlag{Name: "metadata-dir", Usage: "private metadata directory (default ~/.local/state/neroka/metadata/photobooth)"},
		&cli.StringFlag{Name: "prompts-dir", Usage: "directory with system/ and user/ prompt markdown (overrides embedded)"},
		&cli.StringFlag{Name: "expression", Usage: "force an expression"},
		&cli.BoolFlag{Name: "random-expression", Usage: "pick a random expression"},
		&cli.BoolFlag{Name: "no-modifiers", Usage: "disable random modifiers"},
		&cli.IntFlag{Name: "modifiers-min", Value: defaultModMin, Usage: "minimum modifier categories (default 2)"},
		&cli.IntFlag{Name: "modifiers-max", Value: defaultModMax, Usage: "maximum modifier categories (default 4)"},
		&cli.BoolFlag{Name: "dry-run", Usage: "show the prompt without generating"},
		&cli.BoolFlag{Name: "json", Usage: "print a JSON result"},
		&cli.IntFlag{Name: "n", Value: 1, Usage: "number of images (1-4)"},
	}
}

func runAction(_ context.Context, cmd *cli.Command) error {
	opts := optionsFromCommand(cmd)
	if strings.TrimSpace(opts.request) == "" {
		printUsage(cmd.ErrWriter, fullHelpRequested())

		return newExitError("a request is required", exitUsage)
	}

	if err := validateOptions(opts); err != nil {
		return newExitError(err.Error(), exitUsage)
	}

	res, err := execute(opts)
	if err != nil {
		return newExitError(err.Error(), exitError)
	}

	return emitResult(opts, res, cmd.Writer)
}

func optionsFromCommand(cmd *cli.Command) options {
	return options{
		request:          strings.TrimSpace(strings.Join(cmd.Args().Slice(), " ")),
		outDir:           cmd.String("out"),
		name:             cmd.String("name"),
		ratio:            cmd.String("ratio"),
		ref:              cmd.String("ref"),
		effort:           cmd.String("effort"),
		provider:         cmd.String("provider"),
		metadataDir:      cmd.String("metadata-dir"),
		promptsDir:       cmd.String("prompts-dir"),
		expression:       cmd.String("expression"),
		randomExpression: cmd.Bool("random-expression"),
		noModifiers:      cmd.Bool("no-modifiers"),
		modifierMin:      cmd.Int("modifiers-min"),
		modifierMax:      cmd.Int("modifiers-max"),
		dryRun:           cmd.Bool("dry-run"),
		jsonOutput:       cmd.Bool("json"),
		n:                cmd.Int("n"),
	}
}

func fullHelpRequested() bool {
	v := strings.TrimSpace(os.Getenv("PHOTOBOOTH_FULL_HELP"))

	return v != "" && v != "0" && strings.ToLower(v) != "false"
}

// publicResult contains only the artifact paths safe to show to the caller.
// Prompts, models, settings, modifiers and other metadata stay in the private
// metadata directory.
type publicResult struct {
	ImagePath  string   `json:"image_path,omitempty"`
	ImagePaths []string `json:"image_paths,omitempty"`
	DryRun     bool     `json:"dry_run,omitempty"`
}

func emitResult(opts options, res result, stdout io.Writer) error {
	if opts.jsonOutput {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")

		if err := enc.Encode(publicResult{
			ImagePath:  res.ImagePath,
			ImagePaths: res.ImagePaths,
			DryRun:     res.DryRun,
		}); err != nil {
			return newExitError(fmt.Sprintf("encode result: %v", err), exitError)
		}

		return nil
	}

	if res.ImagePath != "" {
		writeLine(stdout, res.ImagePath+"\n")

		return nil
	}

	if res.DryRun {
		writeLine(stdout, "dry-run\n")
	}

	return nil
}

func validateOptions(opts options) error {
	if opts.n < 1 || opts.n > 4 {
		return fmt.Errorf("--n must be between 1 and 4, got %d", opts.n)
	}

	if opts.ratio != "" && !validRatio(opts.ratio) {
		return fmt.Errorf("invalid --ratio %q (allowed: 1:1, 16:9, 9:16, 3:2, 2:3, 4:3, 3:4)", opts.ratio)
	}

	if opts.expression != "" && opts.randomExpression {
		return errors.New("--expression and --random-expression are mutually exclusive")
	}

	if !validEffort(opts.effort) {
		return fmt.Errorf("invalid --effort %q (allowed: low, high, max)", opts.effort)
	}

	if !validProvider(providerOrDefault(opts.provider)) {
		return fmt.Errorf("invalid --provider %q (allowed: nanogpt, nanogpt-legacy)", opts.provider)
	}

	if opts.modifierMin < 0 || opts.modifierMax < 0 || opts.modifierMin > opts.modifierMax {
		return fmt.Errorf("invalid modifier range: --modifiers-min %d --modifiers-max %d", opts.modifierMin, opts.modifierMax)
	}

	return nil
}

func writeLine(w io.Writer, s string) {
	_, _ = io.WriteString(w, s)
}

func printUsage(w io.Writer, full bool) {
	if full {
		writeLine(w, fullUsageText)

		return
	}

	writeLine(w, minimalHelpText)
}
