package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/TejasMehra/RustRush/internal/rustrush"
)

func httpCommand(args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		fmt.Fprintln(os.Stdout, "Usage: rustrush http init | rustrush http demo --allow-execute | rustrush http compare [--config PATH] --allow-execute")
		fmt.Fprintln(os.Stdout, "Compare equivalent running services using closed-loop HTTP requests in isolated Docker containers.")
		return nil
	}
	switch args[0] {
	case "init":
		return httpInit(args[1:])
	case "compare":
		return httpCompare(args[1:])
	case "demo":
		return httpDemo(args[1:])
	default:
		return fmt.Errorf("unknown HTTP command %q; run `rustrush http --help`", args[0])
	}
}

func httpCompare(args []string) error {
	flags := flag.NewFlagSet("http compare", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	config := flags.String("config", rustrush.HTTPConfigFilename, "HTTP profile path")
	allow := flags.Bool("allow-execute", false, "consent to build and execute both services in isolated containers")
	verbose := flags.Bool("verbose", false, "show additional report details")
	help, err := parseFlags(flags, args)
	if err != nil || help {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("http compare accepts no positional arguments")
	}
	if *config == "" {
		return errors.New("--config path must not be empty")
	}
	if !*allow {
		if *config == rustrush.HTTPConfigFilename {
			return errors.New("review the configured services, then run `rustrush http compare --allow-execute`")
		}
		return fmt.Errorf("review the configured services, then run `rustrush http compare --config %q --allow-execute`", *config)
	}
	profile, err := rustrush.LoadHTTPProfile(*config)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && *config == rustrush.HTTPConfigFilename {
			return errors.New("no rustrush.http.json found; run `rustrush http init` first")
		}
		return fmt.Errorf("invalid HTTP configuration: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	report, err := rustrush.RunHTTPComparison(ctx, profile, *allow)
	if err != nil && report.SchemaVersion == "" {
		return err
	}
	jsonPath, mdPath, writeErr := rustrush.WriteHTTPReport(profile.Output, report)
	if writeErr != nil {
		return errors.Join(err, writeErr)
	}
	if printErr := rustrush.PrintHTTPResult(os.Stdout, report); printErr != nil {
		return errors.Join(err, printErr)
	}
	fmt.Printf("\nReports: %s\n         %s\n", jsonPath, mdPath)
	if *verbose {
		for _, line := range report.Methodology {
			fmt.Printf("- %s\n", line)
		}
		for _, line := range report.Limitations {
			fmt.Printf("- %s\n", line)
		}
	}
	return err
}
