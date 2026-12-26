package database

import (
	"fmt"
	"path/filepath"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
)

func ApplyMigrations(databaseURL, migrationsDir string) error {
	absoluteDir, err := filepath.Abs(migrationsDir)
	if err != nil {
		return fmt.Errorf("resolve migration directory: %w", err)
	}
	migrator, err := migrate.New("file://"+filepath.ToSlash(absoluteDir), databaseURL)
	if err != nil {
		return fmt.Errorf("initialize database migrations: %w", err)
	}
	defer func() {
		_, _ = migrator.Close()
	}()
	if err := migrator.Up(); err != nil && err != migrate.ErrNoChange {
		return fmt.Errorf("apply database migrations: %w", err)
	}
	return nil
}
