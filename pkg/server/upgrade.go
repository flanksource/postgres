package server

import (
	"fmt"
	"github.com/lib/pq"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/flanksource/clicky"
	"github.com/flanksource/clicky/api/icons"
	"github.com/flanksource/postgres/pkg"
	"github.com/flanksource/postgres/pkg/config"
)

func (p *Postgres) Upgrade(targetVersion int) error {

	// Detect current version
	currentVersion, err := p.DetectVersion()
	if err != nil {
		return fmt.Errorf("failed to detect current PostgreSQL version: %w", err)
	}

	if err := pkg.ValidateUpgrade(currentVersion, targetVersion); err != nil {
		return err
	}
	if currentVersion == targetVersion {
		return nil
	}
	p.BinDir = p.resolveBinDir(currentVersion)

	// Check if data exists
	if !p.Exists() {
		return fmt.Errorf("PostgreSQL data directory does not exist at %s", p.DataDir)
	}

	// Ensure PostgreSQL is stopped before upgrade
	if p.IsRunning() {
		fmt.Println("🛑 Stopping PostgreSQL for upgrade...")
		if err := p.Stop(); err != nil {
			return fmt.Errorf("failed to stop PostgreSQL before upgrade: %w", err)
		}
	}

	// Setup backup directory structure
	backupDir := filepath.Join(p.DataDir, "backups")
	if err := os.MkdirAll(backupDir, 0750); err != nil {
		return fmt.Errorf("failed to create backup directory: %w", err)
	}

	// Backup current data
	originalBackupPath := filepath.Join(backupDir, fmt.Sprintf("data-%d", currentVersion))
	fmt.Printf("📦 Backing up current data to %s...\n", originalBackupPath)

	if err := p.backupDataDirectory(originalBackupPath); err != nil {
		return fmt.Errorf("failed to backup data directory: %w", err)
	}

	// Perform sequential upgrades
	for version := currentVersion; version < targetVersion; version++ {
		nextVersion := version + 1
		fmt.Println(clicky.Text("").Add(icons.ArrowUp).Append(" Upgrading Postgres from", "font-bold text-red-500").Append(version).Append("to").Append(nextVersion).String())

		if err := p.upgradeSingle(version, nextVersion); err != nil {
			return fmt.Errorf("upgrade from %d to %d failed: %w", version, nextVersion, err)
		}
	}

	// Update binary directory for new version
	p.BinDir = p.resolveBinDir(targetVersion)

	fmt.Printf("\n🎉 All upgrades completed successfully!\n")
	fmt.Printf("✅ Final version: PostgreSQL %d\n", targetVersion)
	fmt.Printf("💾 Original data preserved in %s\n", originalBackupPath)

	return nil
}

// runPgUpgrade executes the pg_upgrade command
func (p *Postgres) runPgUpgrade(oldBinDir, newBinDir, oldDataDir, newDataDir string) error {
	// Create socket directory
	socketDir := "/var/run/postgresql"
	if err := os.MkdirAll(socketDir, 0755); err != nil {
		return fmt.Errorf("failed to create socket directory: %w", err)
	}

	// Change to parent directory for pg_upgrade
	originalDir, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("failed to get current directory: %w", err)
	}

	if err := os.Chdir(filepath.Dir(p.DataDir)); err != nil {
		return fmt.Errorf("failed to change directory: %w", err)
	}
	defer os.Chdir(originalDir)

	// pg_upgrade connects as the bootstrap role over its private Unix socket.
	// Match the OS account even when the cluster was initialized with a custom role.
	account, err := user.Current()
	if err != nil {
		return err
	}
	if strings.ContainsAny(account.Username+p.Username, "\r\n\x00") {
		return fmt.Errorf("invalid upgrade account")
	}
	private, err := os.MkdirTemp(socketDir, "upgrade-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(private)
	ident := fmt.Sprintf("upgrade %s %s\n", pq.QuoteIdentifier(account.Username), pq.QuoteIdentifier(p.Username))
	if err := os.WriteFile(filepath.Join(private, "pg_ident.conf"), []byte(ident), 0600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(private, "pg_hba.conf"), []byte("local all all peer map=upgrade\n"), 0600); err != nil {
		return err
	}
	options := "-c hba_file=" + private + "/pg_hba.conf -c ident_file=" + private + "/pg_ident.conf"
	upgradeArgs := []string{
		"--old-options=" + options,
		// pg_restore must register the pgsodium security label provider before restoring keys.
		"--new-options=" + options + " -c session_preload_libraries=pgsodium",
		"--username=" + p.Username,
		"--old-bindir=" + oldBinDir,
		"--new-bindir=" + newBinDir,
		"--old-datadir=" + oldDataDir,
		"--new-datadir=" + newDataDir,
		"--socketdir=" + private,
	}

	checkArgs := append(upgradeArgs, "--check")
	fmt.Println("Checking cluster compatibility...")
	fmt.Println("pg_upgrade check args:", strings.Join(checkArgs, "\n"))
	checkProcess := clicky.Exec(filepath.Join(newBinDir, "pg_upgrade"), checkArgs...).Run()
	if checkProcess.Err != nil {
		return fmt.Errorf("pg_upgrade compatibility check failed: %w, output: %s", checkProcess.Err, checkProcess.Out())
	}

	fmt.Println("Performing upgrade...")
	upgradeProcess := clicky.Exec(filepath.Join(newBinDir, "pg_upgrade"), upgradeArgs...).Run()

	p.lastStdout = upgradeProcess.GetStdout()
	p.lastStderr = upgradeProcess.GetStderr()

	if upgradeProcess.Err != nil {
		return fmt.Errorf("pg_upgrade failed: %w, output: %s", upgradeProcess.Err, upgradeProcess.Out())
	}

	return nil
}

// moveUpgradedData moves the upgraded data from upgrade directory to main data directory
func (p *Postgres) moveUpgradedData(newDataDir string) error {
	// Remove all files from main data directory except backups and upgrades
	entries, err := os.ReadDir(p.DataDir)
	if err != nil {
		return fmt.Errorf("failed to read data directory: %w", err)
	}

	for _, entry := range entries {
		name := entry.Name()
		if name == "backups" || name == "upgrades" {
			continue
		}

		path := filepath.Join(p.DataDir, name)
		if err := os.RemoveAll(path); err != nil {
			return fmt.Errorf("failed to remove %s: %w", path, err)
		}
	}

	// Move all files from new data directory to main data directory
	newEntries, err := os.ReadDir(newDataDir)
	if err != nil {
		return fmt.Errorf("failed to read new data directory: %w", err)
	}

	for _, entry := range newEntries {
		name := entry.Name()
		sourcePath := filepath.Join(newDataDir, name)
		destPath := filepath.Join(p.DataDir, name)

		if err := os.Rename(sourcePath, destPath); err != nil {
			return fmt.Errorf("failed to move %s: %w", name, err)
		}
	}

	// Clean up the upgrade directory
	if err := os.RemoveAll(filepath.Dir(newDataDir)); err != nil {
		fmt.Printf("Warning: failed to clean up upgrade directory: %v\n", err)
	}

	return nil
}

// backupDataDirectory creates a backup of the current data directory
func (p *Postgres) backupDataDirectory(backupPath string) error {
	entries, err := os.ReadDir(p.DataDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(backupPath), 0700); err != nil {
		return err
	}
	if err := os.Mkdir(backupPath, 0700); err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Name() == "backups" || entry.Name() == "upgrades" {
			continue
		}
		src := filepath.Join(p.DataDir, entry.Name())
		if res := clicky.Exec("cp", "-a", src, backupPath).Run(); res.Err != nil {
			return fmt.Errorf("copy %s: %w", src, res.Err)
		}
	}
	return nil
}

func (p *Postgres) upgradeSingle(fromVersion, toVersion int) error {
	oldBinDir := p.resolveBinDir(fromVersion)
	newBinDir := p.resolveBinDir(toVersion)
	upgradeDir := filepath.Join(p.DataDir, "upgrades")
	newDataDir := filepath.Join(upgradeDir, strconv.Itoa(toVersion))

	// Clean up any existing upgrade directory from previous failed attempts
	if _, err := os.Stat(newDataDir); err == nil {
		fmt.Printf("🧹 Cleaning up existing upgrade directory: %s\n", newDataDir)
		if err := os.RemoveAll(newDataDir); err != nil {
			return fmt.Errorf("failed to clean up existing upgrade directory: %w", err)
		}
	}

	fmt.Printf("🔍 Running pre-upgrade checks for PostgreSQL %d...\n", fromVersion)

	// Validate current cluster
	if err := p.validateCluster(oldBinDir, p.DataDir, fromVersion); err != nil {
		return fmt.Errorf("pre-upgrade validation failed: %w", err)
	}

	// Start old cluster temporarily to detect settings
	fmt.Printf("🔍 Detecting old cluster configuration...\n")
	oldServer := &Postgres{DataDir: p.DataDir, BinDir: oldBinDir, Config: p.Config, Username: p.Username, Database: "postgres", Host: "127.0.0.1", Password: p.Password}
	control, err := oldServer.GetControlData()
	if err != nil {
		return fmt.Errorf("detect checksum settings: %w", err)
	}

	if err := oldServer.Start(); err != nil {
		return fmt.Errorf("failed to start old cluster for detection: %w", err)
	}

	// Get current configuration
	oldConf, err := oldServer.GetCurrentConf()
	if err != nil {
		oldServer.Stop()
		return fmt.Errorf("failed to detect old cluster configuration: %w", err)
	}

	// Stop old cluster
	if err := oldServer.Stop(); err != nil {
		return fmt.Errorf("failed to stop old cluster: %w", err)
	}

	// Extract initdb-applicable settings
	initdbConf := oldConf.ToConf().ForInitDB()
	fmt.Printf("✅ Detected initdb settings: %v\n", initdbConf)

	fmt.Printf("✅ Pre-upgrade checks completed for PostgreSQL %d\n", fromVersion)

	// Initialize new cluster with detected settings
	fmt.Printf("🔧 Initializing PostgreSQL %d cluster...\n", toVersion)
	if err := p.initNewClusterWithConf(newBinDir, newDataDir, initdbConf, toVersion, control.DataPageChecksumVersion); err != nil {
		return fmt.Errorf("failed to initialize new cluster: %w", err)
	}

	// Run pg_upgrade
	fmt.Printf("⚡ Performing pg_upgrade from PostgreSQL %d to %d...\n", fromVersion, toVersion)
	if err := p.runPgUpgrade(oldBinDir, newBinDir, p.DataDir, newDataDir); err != nil {
		return fmt.Errorf("pg_upgrade failed: %w", err)
	}

	const preloadFile = "postgresql.extensions.conf"
	if data, err := os.ReadFile(filepath.Join(p.DataDir, preloadFile)); err == nil {
		if err := os.WriteFile(filepath.Join(newDataDir, preloadFile), data, 0600); err != nil {
			return err
		}
		if err := config.EnsureIncludeDirective(filepath.Join(newDataDir, "postgresql.conf"), preloadFile); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	// Post-upgrade validation
	fmt.Printf("🔍 Running post-upgrade checks for PostgreSQL %d...\n", toVersion)
	if err := p.validateCluster(newBinDir, newDataDir, toVersion); err != nil {
		return fmt.Errorf("post-upgrade validation failed: %w", err)
	}

	// Move upgraded data to main location
	fmt.Printf("📦 Moving PostgreSQL %d data to main location...\n", toVersion)
	if err := p.moveUpgradedData(newDataDir); err != nil {
		return fmt.Errorf("failed to move upgraded data: %w", err)
	}

	fmt.Printf("✅ Upgrade from PostgreSQL %d to %d completed successfully!\n", fromVersion, toVersion)
	return nil
}
