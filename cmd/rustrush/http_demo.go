package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	httpservices "github.com/TejasMehra/RustRush/examples/http-services"
)

func httpDemo(args []string) (err error) {
	flags := flag.NewFlagSet("http demo", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	language := flags.String("baseline-language", "go", "baseline language: go, python, or nodejs")
	duration := flags.String("duration", "3s", "duration of each measured trial")
	warmup := flags.String("warmup", "1s", "warm-up before each trial")
	generatorCPUs := flags.String("generator-cpus", "2", "load-generator CPU limit; leave capacity for the service and host")
	allow := flags.Bool("allow-execute", false, "consent to execute the synthetic HTTP services in Docker")
	help, err := parseFlags(flags, args)
	if err != nil || help {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("http demo accepts no positional arguments")
	}
	names := map[string]string{"go": "go", "python": "python", "nodejs": "node"}
	name, ok := names[*language]
	if !ok {
		return errors.New("--baseline-language must be go, python, or nodejs")
	}
	if !*allow {
		return fmt.Errorf("review the synthetic demo, then run `rustrush http demo --baseline-language %s --allow-execute`", *language)
	}
	root, err := os.MkdirTemp("", "rustrush-http-demo-*")
	if err != nil {
		return fmt.Errorf("create HTTP demo workspace: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(root)) }()
	for _, path := range []string{"go/main.go", "python/server.py", "node/server.js", "rust/main.rs", "fixtures/valid.json"} {
		data, err := httpservices.Files.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read embedded HTTP demo: %w", err)
		}
		target := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(target, data, 0o600); err != nil {
			return err
		}
	}
	data, err := httpservices.Files.ReadFile(name + ".json")
	if err != nil {
		return fmt.Errorf("read embedded HTTP profile: %w", err)
	}
	var profile map[string]any
	if err := json.Unmarshal(data, &profile); err != nil {
		return fmt.Errorf("decode embedded HTTP profile: %w", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	profile["warmup"], profile["duration"], profile["concurrency"] = *warmup, *duration, []int{1, 8}
	profile["generator_cpus"], profile["generator_memory"] = *generatorCPUs, "512m"
	profile["output"] = filepath.Join(cwd, "results", "http-demo")
	data, err = json.Marshal(profile)
	if err != nil {
		return err
	}
	config := filepath.Join(root, "demo.json")
	if err := os.WriteFile(config, data, 0o600); err != nil {
		return err
	}
	fmt.Println("Synthetic HTTP demo: not a production benchmark. No images are downloaded.")
	fmt.Println("Preparing services and running warm-ups and paired trials; this can take a few minutes.")
	if err := httpCompare([]string{"--config", config, "--allow-execute"}); err != nil {
		return err
	}
	trialDuration, err := time.ParseDuration(*duration)
	if err != nil {
		return fmt.Errorf("invalid demo duration: %w", err)
	}
	if trialDuration < 10*time.Minute {
		longer := trialDuration * 2
		if longer > 10*time.Minute {
			longer = 10 * time.Minute
		}
		fmt.Printf("For longer trials: rustrush http demo --baseline-language %s --warmup %s --duration %s --generator-cpus %s --allow-execute\n", *language, *warmup, longer, *generatorCPUs)
	}
	if *generatorCPUs == "2" {
		fmt.Printf("If the generator is saturated and Docker has spare capacity: rustrush http demo --baseline-language %s --warmup %s --duration %s --generator-cpus 4 --allow-execute\n", *language, *warmup, *duration)
	} else {
		fmt.Println("If the generator is saturated, increase --generator-cpus only when Docker has spare capacity.")
	}
	return nil
}
