package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/merlinz01/gnotus/internal/config"
)

// dropRoot switches to the GNOTUS_RUN_AS_USER user when running as root,
// first giving it the database and uploads, which earlier versions of the
// Docker image created as root. This keeps existing deployments working
// without changing the data directory's owner by hand, and also applies to
// commands run with docker compose exec.
func dropRoot(settings *config.Settings) error {
	runAsUser := settings.RunAsUser
	if runAsUser == "" || os.Getuid() != 0 {
		return nil
	}
	u, err := user.Lookup(runAsUser)
	if err != nil {
		return fmt.Errorf("looking up GNOTUS_RUN_AS_USER: %w", err)
	}
	uid, err := strconv.Atoi(u.Uid)
	if err != nil {
		return err
	}
	gid, err := strconv.Atoi(u.Gid)
	if err != nil {
		return err
	}
	if err := chownData(settings, runAsUser, uid, gid); err != nil {
		return fmt.Errorf("giving the data to the %s user: %w", runAsUser, err)
	}
	if err := syscall.Setgroups(nil); err != nil {
		return err
	}
	if err := syscall.Setgid(gid); err != nil {
		return err
	}
	if err := syscall.Setuid(uid); err != nil {
		return err
	}
	slog.Debug("Switched user", "user", runAsUser)
	if os.Getuid() == 0 || os.Geteuid() == 0 {
		return fmt.Errorf("still running as root after switching to the %s user", runAsUser)
	}
	return nil
}

// chownData gives the user the database's directory, which SQLite and the
// migration backups create files in, the database's files, and the uploads.
// Other files in the database's directory, like Caddy's, are left alone.
func chownData(settings *config.Settings, runAsUser string, uid, gid int) error {
	chown := func(path string) error {
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
		if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) == uid && int(st.Gid) == gid {
			return nil
		}
		slog.Debug("Changing owner", "path", path, "user", runAsUser)
		return os.Lchown(path, uid, gid)
	}
	dbPath, err := settings.SQLitePath()
	if err != nil {
		return err
	}
	if dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:") {
		dir := filepath.Dir(dbPath)
		if err := chown(dir); err != nil {
			return err
		}
		// The database, its -wal and -shm files and its backups
		matches, err := filepath.Glob(filepath.Join(dir, glob(filepath.Base(dbPath))+"*"))
		if err != nil {
			return err
		}
		for _, path := range matches {
			if err := chown(path); err != nil {
				return err
			}
		}
	}
	// The server creates the uploads directory when it's first needed
	return filepath.WalkDir(settings.UploadsDir, func(path string, _ fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && path == settings.UploadsDir {
			return nil
		} else if err != nil {
			return err
		}
		return chown(path)
	})
}

// glob escapes the pattern characters in a file name.
func glob(name string) string {
	var b strings.Builder
	for _, r := range name {
		if strings.ContainsRune(`*?[\`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}
