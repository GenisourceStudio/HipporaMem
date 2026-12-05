// Command hippora-admin provides offline data-management commands for the
// Hippora Desktop single-machine edition: backup, verify, restore, and list
// (docs 11 §14). Restore must be run with the server stopped.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"hippora/internal/adapters/sqlite"
	"hippora/internal/app"
	"hippora/internal/config"
)

func main() {
	configPath := flag.String("config", "", "path to config file")
	flag.Parse()

	args := flag.Args()
	if len(args) == 0 {
		usage()
		os.Exit(2)
	}

	cfg, _, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "load config:", err)
		os.Exit(1)
	}

	ctx := context.Background()

	// For restore, do NOT open the live store first (opening would create/truncate
	// the target file and hold a handle that conflicts with the file swap).
	if len(args) > 0 && args[0] == "restore" {
		svc := app.NewBackupService(nil, "")
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: hippora-admin restore <backup.db>")
			os.Exit(2)
		}
		if err := svc.Restore(ctx, args[1], cfg.Storage.DBPath); err != nil {
			fmt.Fprintln(os.Stderr, "restore:", err)
			os.Exit(1)
		}
		fmt.Println("restored:", cfg.Storage.DBPath)
		return
	}

	store, err := sqlite.Open(ctx, cfg.Storage.DBPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open store:", err)
		os.Exit(1)
	}
	defer store.Close()

	svc := app.NewBackupService(store, "")

	switch args[0] {
	case "backup":
		destDir := "backups"
		if len(args) > 1 {
			destDir = args[1]
		}
		path, err := svc.Backup(ctx, destDir)
		if err != nil {
			fmt.Fprintln(os.Stderr, "backup:", err)
			os.Exit(1)
		}
		fmt.Println("backup written:", path)

	case "verify":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: hippora-admin verify <backup.db>")
			os.Exit(2)
		}
		ver, err := svc.Verify(ctx, args[1])
		if err != nil {
			fmt.Fprintln(os.Stderr, "verify:", err)
			os.Exit(1)
		}
		fmt.Printf("backup ok, schema version=%d\n", ver)

	case "list":
		dir := "backups"
		if len(args) > 1 {
			dir = args[1]
		}
		paths, err := svc.ListBackups(dir)
		if err != nil {
			fmt.Fprintln(os.Stderr, "list:", err)
			os.Exit(1)
		}
		for _, p := range paths {
			fmt.Println(p)
		}

	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage: hippora-admin <command> [args]

commands:
  backup [dir]            write a timestamped consistent snapshot
  verify <backup.db>      run integrity_check + report schema version
  restore <backup.db>     restore from backup (server must be stopped)
  list [dir]              list backups, newest first`)
}
