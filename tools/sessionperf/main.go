// Command sessionperf writes the native session fixtures used by the iOS
// performance harness.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"switchboard/internal/sessionperf"
)

func main() {
	out := flag.String("out", "ios/build/sessionperf", "fixture output directory")
	flag.Parse()
	if err := generate(*out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func generate(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, profile := range sessionperf.Profiles {
		path := filepath.Join(dir, profile.Name+".json")
		f, err := os.Create(path)
		if err != nil {
			return err
		}
		encodeErr := json.NewEncoder(f).Encode(sessionperf.Build(profile))
		closeErr := f.Close()
		if encodeErr != nil {
			return fmt.Errorf("encode %s: %w", path, encodeErr)
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}
