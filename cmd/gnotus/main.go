// Command gnotus runs the Gnotus knowledge base server and its management commands.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/merlinz01/gnotus/internal/config"
	"github.com/merlinz01/gnotus/internal/dump"
	"github.com/merlinz01/gnotus/internal/password"
	"github.com/merlinz01/gnotus/internal/search"
	"github.com/merlinz01/gnotus/internal/server"
	"github.com/merlinz01/gnotus/internal/store"
)

const usage = `Usage: gnotus [command] [options]

Commands:
  serve        Run the web server (the default)
  migrate      Bring the database schema up to date
  create-user  Create a user
  sample-db    Create a new database with sample users and documents
  dump         Dump the documents to Markdown files
  index        Rebuild the search index
  backup       Copy the database, even while the server is running
  healthcheck  Check that the server is up and can read the database
  version      Print the version

Settings are read from GNOTUS_* environment variables. Run
"gnotus <command> -h" for a command's options.
`

func main() {
	args := os.Args[1:]
	command := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		command, args = args[0], args[1:]
	}
	commands := map[string]func([]string) error{
		"serve":       serve,
		"migrate":     migrate,
		"create-user": createUser,
		"sample-db":   sampleDB,
		"dump":        dumpDocs,
		"index":       index,
		"backup":      backupDB,
		"healthcheck": healthcheck,
		"version":     printVersion,
	}
	run, ok := commands[command]
	if !ok {
		if command != "help" {
			fmt.Fprintf(os.Stderr, "Unknown command %q\n\n", command)
		}
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err := run(args); err != nil {
		if _, ok := errors.AsType[usageError](err); ok {
			fmt.Fprintln(os.Stderr, "Error:", err)
			os.Exit(2)
		}
		slog.Error(err.Error())
		os.Exit(1)
	}
}

// version is set at build time with -ldflags "-X main.version=..."
var version = "dev"

func printVersion(args []string) error {
	_ = flag.NewFlagSet("version", flag.ExitOnError).Parse(args) // Exits on error
	fmt.Println("gnotus", version)
	return nil
}

type usageError string

func (e usageError) Error() string { return string(e) }

// setup loads the settings, sets up logging and opens the migrated database.
func setup() (*config.Settings, *store.DB, error) {
	return open(true)
}

// open loads the settings, sets up logging and opens the database,
// migrating it if asked to.
func open(migrate bool) (*config.Settings, *store.DB, error) {
	settings, err := config.Load()
	if err != nil {
		return nil, nil, fmt.Errorf("loading settings: %w", err)
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: settings.SlogLevel()})))
	if err := dropRoot(settings); err != nil {
		return nil, nil, err
	}
	path, err := settings.SQLitePath()
	if err != nil {
		return nil, nil, err
	}
	db, err := store.Open(path)
	if err != nil {
		return nil, nil, err
	}
	if !migrate {
		return settings, db, nil
	}
	if err := db.Migrate(context.Background()); err != nil {
		db.Close()
		return nil, nil, err
	}
	return settings, db, nil
}

func serve(args []string) error {
	flags := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := flags.String("addr", "", "address to listen on (default $GNOTUS_LISTEN_ADDR or :8080)")
	_ = flags.Parse(args) // Exits on error
	settings, db, err := setup()
	if err != nil {
		return err
	}
	defer db.Close()
	if *addr != "" {
		settings.ListenAddr = *addr
	}
	srv, err := server.New(settings, db)
	if err != nil {
		return err
	}
	httpServer := &http.Server{
		Addr:              settings.ListenAddr,
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       server.ReadTimeout,
		WriteTimeout:      server.WriteTimeout,
		IdleTimeout:       2 * time.Minute,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errs := make(chan error, 1)
	go func() {
		slog.Info("Listening", "addr", settings.ListenAddr, "version", version)
		errs <- httpServer.ListenAndServe()
	}()
	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}
	slog.Info("Shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return httpServer.Shutdown(shutdownCtx)
}

func migrate(args []string) error {
	_ = flag.NewFlagSet("migrate", flag.ExitOnError).Parse(args) // Exits on error
	_, db, err := setup()
	if err != nil {
		return err
	}
	db.Close()
	fmt.Println("The database is up to date.")
	return nil
}

func prompt(reader *bufio.Reader, label string) (string, error) {
	fmt.Print(label + ": ")
	line, err := reader.ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func promptPassword(reader *bufio.Reader, label string) (string, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return prompt(reader, label)
	}
	fmt.Print(label + ": ")
	pw, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Println()
	return string(pw), err
}

func createUser(args []string) error {
	flags := flag.NewFlagSet("create-user", flag.ExitOnError)
	admin := flags.Bool("admin", false, "make the user an admin")
	username := flags.String("username", "", "username of the new user (prompted for if not given)")
	pw := flags.String("password", "", "password of the new user (prompted for if not given)")
	_ = flags.Parse(args) // Exits on error
	adminSet := false
	flags.Visit(func(f *flag.Flag) { adminSet = adminSet || f.Name == "admin" })
	reader := bufio.NewReader(os.Stdin)
	var err error
	if !adminSet {
		answer, err := prompt(reader, "Admin [y/N]")
		if err != nil {
			return err
		}
		*admin, _ = config.ParseBool(answer)
	}
	if *username == "" {
		if *username, err = prompt(reader, "Username"); err != nil {
			return err
		}
	}
	if *pw == "" {
		if *pw, err = promptPassword(reader, "Password"); err != nil {
			return err
		}
		again, err := promptPassword(reader, "Repeat for confirmation")
		if err != nil {
			return err
		}
		if again != *pw {
			return usageError("the passwords don't match")
		}
	}
	if *username == "" || *pw == "" {
		return usageError("the username and password are required")
	}
	if err := server.CheckNewUser(*username, *pw); err != nil {
		return usageError(err.Error())
	}
	_, db, err := setup()
	if err != nil {
		return err
	}
	defer db.Close()
	if taken, err := db.UsernameTaken(context.Background(), *username, 0); err != nil {
		return err
	} else if taken {
		return usageError("the username already exists")
	}
	role := store.RoleUser
	if *admin {
		role = store.RoleAdmin
	}
	user := &store.User{Username: *username, PasswordHash: password.Hash(*pw), Role: role, IsActive: true}
	if err := db.CreateUser(context.Background(), user); err != nil {
		return fmt.Errorf("creating user: %w", err)
	}
	fmt.Println("User created:", user.Username)
	return nil
}

func sampleDB(args []string) error {
	flags := flag.NewFlagSet("sample-db", flag.ExitOnError)
	pw := flags.String("password", "password", "password of the sample users")
	_ = flags.Parse(args) // Exits on error
	if err := server.CheckNewUser("admin", *pw); err != nil {
		return usageError(err.Error())
	}
	settings, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading settings: %w", err)
	}
	path, err := settings.SQLitePath()
	if err != nil {
		return err
	}
	if path == ":memory:" {
		return usageError("set GNOTUS_DB_URL to the path of the new database file")
	}
	if _, err := os.Stat(path); err == nil {
		return usageError(fmt.Sprintf("%s already exists; set GNOTUS_DB_URL to the path of a new file", path))
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	settings, db, err := setup()
	if err != nil {
		return err
	}
	defer db.Close()
	data, err := server.CreateSampleData(context.Background(), settings, db, *pw)
	if err != nil {
		return err
	}
	fmt.Println("Created", path, "with these users, whose password is", *pw+":")
	for _, u := range data.Users {
		note := ""
		if !u.IsActive {
			note = ", deactivated"
		}
		fmt.Printf("  %-8s %s%s\n", u.Username, u.Role.Name(), note)
	}
	fmt.Println("A private page is shared at", data.ShareLinkURL)
	return nil
}

func dumpDocs(args []string) error {
	flags := flag.NewFlagSet("dump", flag.ExitOnError)
	dir := flags.String("dir", "", "directory to output Markdown files")
	zipPath := flags.String("zip", "", "zip file to output Markdown files")
	singleFile := flags.String("single-file", "", "single Markdown file for LLMs")
	revisions := flags.Bool("revisions", false, "include revisions")
	public := flags.Bool("public", false, "only dump public documents")
	attachments := flags.Bool("attachments", false, "include attachments")
	_ = flags.Parse(args) // Exits on error
	given := 0
	for _, v := range []string{*dir, *zipPath, *singleFile} {
		if v != "" {
			given++
		}
	}
	if given > 1 {
		return usageError("cannot specify more than one of -dir, -zip, or -single-file")
	}
	if given == 0 {
		return usageError("must specify one of -dir, -zip, or -single-file")
	}
	if *singleFile != "" && (*attachments || *revisions) {
		return usageError("-attachments and -revisions are not supported with -single-file")
	}
	settings, db, err := setup()
	if err != nil {
		return err
	}
	defer db.Close()
	ctx := context.Background()
	opts := dump.Options{
		PublicOnly:         *public,
		IncludeRevisions:   *revisions,
		IncludeAttachments: *attachments,
		UploadsDir:         settings.UploadsDir,
	}
	var target string
	switch {
	case *singleFile != "":
		target, err = *singleFile, dump.ToSingleFile(ctx, db, *singleFile, *public)
	case *zipPath != "":
		target, err = *zipPath, dump.ToZip(ctx, db, *zipPath, opts)
	default:
		target, err = *dir, dump.ToDir(ctx, db, *dir, opts)
	}
	if err != nil {
		return err
	}
	fmt.Printf("Database dumped to %s.\n", target)
	return nil
}

func index(args []string) error {
	_ = flag.NewFlagSet("index", flag.ExitOnError).Parse(args) // Exits on error
	_, db, err := setup()
	if err != nil {
		return err
	}
	defer db.Close()
	indexed, err := search.New(db.DB).Rebuild(context.Background())
	if err != nil {
		return err
	}
	fmt.Printf("Indexed %d documents.\n", indexed)
	return nil
}
