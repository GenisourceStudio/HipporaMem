// Command core-backup manages INF-001 Core SQLite backups: consistent
// snapshot (VACUUM INTO), verify (integrity_check + schema/row counts) and
// offline restore.
//
//	core-backup backup  -db <core.db> -dest <backup.db> [-out report.json]
//	core-backup verify  -file <backup.db> [-out report.json]
//	core-backup restore -file <backup.db> -dest <core.db> [-out report.json]
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"hippora/internal/adapters/sqlitecore"
)

func verifyEncryptedBackup(ctx context.Context, path string) (sqlitecore.BackupInfo, error) {
	key, err := sqlitecore.LoadBackupKeyFromEnv()
	if err != nil {
		return sqlitecore.BackupInfo{}, err
	}
	tmp, err := os.CreateTemp("", "core-backup-verify-*.db")
	if err != nil {
		return sqlitecore.BackupInfo{}, err
	}
	tmpName := tmp.Name()
	tmp.Close()
	_ = os.Remove(tmpName)
	defer os.Remove(tmpName)
	if err := sqlitecore.DecryptBackupFile(path, tmpName, key); err != nil {
		return sqlitecore.BackupInfo{}, err
	}
	return sqlitecore.VerifyBackup(ctx, tmpName)
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: core-backup <backup|verify|restore> [flags]")
		os.Exit(2)
	}
	command := os.Args[1]
	fs := flag.NewFlagSet(command, flag.ExitOnError)
	db := fs.String("db", "", "live Core database (backup only)")
	dest := fs.String("dest", "", "destination path")
	file := fs.String("file", "", "backup file (verify/restore)")
	out := fs.String("out", "", "optional JSON report path")
	encrypt := fs.Bool("encrypt", false, "encrypt the backup with HIPPORA_BACKUP_KEY (AES-256-GCM, HPB1 container)")
	_ = fs.Parse(os.Args[2:])
	ctx := context.Background()

	var writeJSON func(any)
	writeJSON = func(v any) {
		b, _ := json.MarshalIndent(v, "", "  ")
		if *out == "" {
			fmt.Println(string(b))
			return
		}
		if err := os.WriteFile(*out, append(b, '\n'), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Fprintln(os.Stderr, "wrote", *out)
	}

	switch command {
	case "backup":
		if *db == "" || *dest == "" {
			fmt.Fprintln(os.Stderr, "core-backup backup: -db and -dest are required")
			os.Exit(2)
		}
		store, err := sqlitecore.Open(ctx, *db)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer store.Close()
		if err := sqlitecore.BackupTo(ctx, store, *dest); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if *encrypt {
			key, err := sqlitecore.LoadBackupKeyFromEnv()
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			encDest := *dest + ".enc"
			if err := sqlitecore.EncryptBackupFile(*dest, encDest, key, true); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			*dest = encDest
		}
		info, err := sqlitecore.VerifyBackup(ctx, *dest)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		writeJSON(info)
	case "verify":
		if *file == "" {
			fmt.Fprintln(os.Stderr, "core-backup verify: -file is required")
			os.Exit(2)
		}
		if enc, _ := sqlitecore.IsEncryptedBackup(*file); enc {
			info, err := verifyEncryptedBackup(ctx, *file)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			writeJSON(info)
			return
		}
		info, err := sqlitecore.VerifyBackup(ctx, *file)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		writeJSON(info)
	case "restore":
		if *file == "" || *dest == "" {
			fmt.Fprintln(os.Stderr, "core-backup restore: -file and -dest are required")
			os.Exit(2)
		}
		if enc, _ := sqlitecore.IsEncryptedBackup(*file); enc {
			key, err := sqlitecore.LoadBackupKeyFromEnv()
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			tmp := *dest + ".decrypt.tmp"
			if err := sqlitecore.DecryptBackupFile(*file, tmp, key); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			info, err := sqlitecore.RestoreBackup(ctx, tmp, *dest)
			_ = os.Remove(tmp)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			writeJSON(info)
			return
		}
		info, err := sqlitecore.RestoreBackup(ctx, *file, *dest)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		writeJSON(info)
	default:
		fmt.Fprintln(os.Stderr, "unknown command; use backup, verify or restore")
		os.Exit(2)
	}
}
