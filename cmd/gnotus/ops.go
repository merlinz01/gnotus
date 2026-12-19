package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/merlinz01/gnotus/internal/config"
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

// healthcheck requests the health check page from the server listening at
// GNOTUS_LISTEN_ADDR, for Docker's health check, as the image has no curl.
func healthcheck(args []string) error {
	flags := flag.NewFlagSet("healthcheck", flag.ExitOnError)
	addr := flags.String("addr", "", "address the server listens on (default $GNOTUS_LISTEN_ADDR or :8080)")
	_ = flags.Parse(args) // Exits on error
	if *addr == "" {
		settings, err := config.Load()
		if err != nil {
			return fmt.Errorf("loading settings: %w", err)
		}
		*addr = settings.ListenAddr
	}
	host, port, err := net.SplitHostPort(*addr)
	if err != nil {
		return usageError(fmt.Sprintf("invalid address %q: %v", *addr, err))
	}
	// A server listening on all addresses is reached on the loopback address
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get("http://" + net.JoinHostPort(host, port) + "/_health")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unhealthy: %s: %s", resp.Status, body)
	}
	_, _ = os.Stdout.Write(body)
	return nil
}
