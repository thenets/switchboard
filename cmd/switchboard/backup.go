package main

// `switchboard backup` and `switchboard restore` (docs/production.md,
// "Step 2: backup and restore"). The work is in internal/backup.

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"switchboard/internal/auth"
	"switchboard/internal/backup"
	"switchboard/internal/machines"
	"switchboard/internal/server"
	"switchboard/internal/version"
)

// binarySchemas: the state file schemas this binary reads.
func binarySchemas() map[string]int {
	return map[string]int{"registry.json": server.RegistrySchema, "auth.json": auth.Schema, "machines.json": machines.Schema}
}

// defaultBackupDir is ~/.local/share/switchboard/backups ($XDG_DATA_HOME).
func defaultBackupDir() string {
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, "switchboard", "backups")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "switchboard", "backups")
}

func defaultChannelsDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "projects", ".switchboard-channels")
}

func backupPathFlags(fs *flag.FlagSet) *backup.Paths {
	p := &backup.Paths{}
	fs.StringVar(&p.State, "state", defaultStateDir(), "state directory")
	fs.StringVar(&p.Config, "config", configDir(), "config directory (agents, client.json, the API key)")
	fs.StringVar(&p.Channels, "channels-dir", defaultChannelsDir(), "the channels' clones")
	return p
}

func cmdBackup(args []string) error {
	fs := flag.NewFlagSet("backup", flag.ExitOnError)
	paths := backupPathFlags(fs)
	out := fs.String("out", "", "the archive (default: a new file in --dir)")
	dir := fs.String("dir", defaultBackupDir(), "the backups folder; it keeps the last --keep archives")
	keep := fs.Int("keep", backup.DefaultKeep, "archives the backups folder keeps")
	clones := fs.Bool("include-clones", false, "add the channels' clones (.git and uncommitted work)")
	secrets := fs.Bool("include-secrets", false, "add the config folder's secrets (client.json, the API key)")
	_ = fs.Parse(args)
	if fs.NArg() > 0 {
		return fmt.Errorf("backup takes no arguments (got %q)", fs.Args())
	}
	r, err := backup.Create(backup.Options{Paths: *paths, Out: *out, Dir: *dir, Keep: *keep,
		IncludeSecrets: *secrets, IncludeClones: *clones,
		Version: version.Version, Build: version.Build, Commit: version.Commit, Schemas: binarySchemas()})
	if r == nil {
		return err
	}
	m := r.Manifest
	fmt.Printf("backup: %s (%s, %d files)\n", r.Path, backup.HumanSize(r.Size), len(m.Files))
	fmt.Printf("  switchboard %s, schemas: registry %d, auth %d, machines %d\n", version.String(),
		m.Schemas["registry.json"], m.Schemas["auth.json"], m.Schemas["machines.json"])
	if *clones {
		fmt.Printf("  channel clones included: %s (plain tar, .git included)\n", backup.HumanSize(r.ClonesSize))
	}
	for _, n := range m.Notes {
		fmt.Println("  note:", n)
	}
	if len(m.LeftOut) > 0 {
		fmt.Println("left out:")
		for _, o := range m.LeftOut {
			fmt.Printf("  %s: %s\n", o.What, o.Why)
		}
	}
	for _, p := range r.Pruned {
		fmt.Println("removed old backup:", p)
	}
	return err
}

func cmdRestore(args []string) error {
	fs := flag.NewFlagSet("restore", flag.ExitOnError)
	paths := backupPathFlags(fs)
	dry := fs.Bool("dry-run", false, "check the backup and list what would change; change nothing")
	force := fs.Bool("force", false, "restore state files written by a newer switchboard (serve then needs --force-schema)")
	addr := fs.String("addr", defaultAddr, "the local server's address; restore refuses while it answers")
	// The archive may come before or after the flags.
	var file string
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		file, args = args[0], args[1:]
	}
	_ = fs.Parse(args)
	if file == "" && fs.NArg() == 1 {
		file = fs.Arg(0)
	} else if fs.NArg() > 0 {
		return fmt.Errorf("restore takes one archive (got %q)", fs.Args())
	}
	if file == "" {
		return errors.New("usage: switchboard restore FILE [--dry-run] [--force]")
	}
	res, err := backup.Restore(backup.RestoreOptions{Paths: *paths, Archive: file, DryRun: *dry, Force: *force,
		Schemas: binarySchemas(), HealthURL: "https://" + *addr + "/health"})
	if errors.Is(err, backup.ErrServerRunning) {
		return fmt.Errorf("%v\n  stop it first: as a service, `launchctl bootout gui/$(id -u)/org.thenets.switchboard` (Linux: `systemctl --user stop` its unit); otherwise Ctrl-C or kill -TERM its `switchboard serve`", err)
	}
	if res == nil {
		return err
	}
	m := res.Manifest
	fmt.Printf("backup of %s: switchboard %s (build %d), schemas: registry %d, auth %d, machines %d; checksums ok\n",
		m.Created.Local().Format("2006-01-02 15:04:05"), m.Version, m.Build,
		m.Schemas["registry.json"], m.Schemas["auth.json"], m.Schemas["machines.json"])
	for _, w := range res.Warnings {
		fmt.Println("warning:", w)
	}
	verb := ""
	if *dry {
		verb = "would "
	}
	for _, c := range res.Changes {
		if c.Action == "same" {
			continue
		}
		line := fmt.Sprintf("  %s%-7s %s", verb, c.Action, c.Path)
		if c.Detail != "" {
			line += " (" + c.Detail + ")"
		}
		fmt.Println(line)
	}
	same := 0
	for _, c := range res.Changes {
		if c.Action == "same" {
			same++
		}
	}
	fmt.Printf("  %d files already as in the backup\n", same)
	if res.Aside != "" {
		fmt.Println("the files it replaced are in", res.Aside)
	}
	if *dry {
		fmt.Println("dry run: nothing changed")
	} else if err == nil {
		fmt.Println("restored; start the server")
	}
	return err
}
