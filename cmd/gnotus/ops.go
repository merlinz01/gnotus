package main

import (
	"context"
	"flag"
	"fmt"
)

func backupDB(args []string) error {
	flags := flag.NewFlagSet("backup", flag.ExitOnError)
	out := flags.String("out", "", "file to copy the database to, which must not exist "+
		"(default next to the database, named like gnotus.db.backup-20260102-150405)")
	_ = flags.Parse(args) // Exits on error
	// The copy is of the database as it is, without migrating it first
	_, db, err := open(false)
	if err != nil {
		return err
	}
	defer db.Close()
	path, err := db.Backup(context.Background(), *out)
	if err != nil {
		return fmt.Errorf("backing up the database: %w", err)
	}
	fmt.Println("Backed up the database to", path)
	return nil
}
