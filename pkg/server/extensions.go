package server

import (
	"fmt"
	catalog "github.com/flanksource/postgres/pkg/extensions"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/flanksource/clicky"
	"github.com/flanksource/postgres/pkg/config"
)

// ListAvailableExtensions returns a list of available PostgreSQL extensions
func (p *Postgres) ListAvailableExtensions() ([]ExtensionInfo, error) {
	results, err := p.SQL("SELECT name, default_version FROM pg_available_extensions ORDER BY name;")
	if err != nil {
		return nil, fmt.Errorf("failed to list available extensions: %w", err)
	}

	var extensions []ExtensionInfo
	for _, row := range results {
		if nameVal, ok := row["name"]; ok {
			if versionVal, ok := row["default_version"]; ok {
				name := fmt.Sprintf("%v", nameVal)
				version := fmt.Sprintf("%v", versionVal)
				extensions = append(extensions, ExtensionInfo{
					Name:      name,
					Version:   version,
					Available: true,
				})
			}
		}
	}

	return extensions, nil
}

// GetSupportedExtensions returns the list of well-known supported extensions
func (p *Postgres) GetSupportedExtensions() []string {
	var names []string
	for _, ext := range catalog.GetDefaultRegistry().List() {
		names = append(names, ext.Name)
	}
	sort.Strings(names)
	return names
}

// InstallExtensions installs the specified PostgreSQL extensions
func (p *Postgres) InstallExtensions(extensions []string) error {
	if len(extensions) == 0 {
		return nil
	}

	registry := catalog.GetDefaultRegistry()
	// Check if PostgreSQL is running by testing connectivity
	if !p.IsRunning() {
		return fmt.Errorf("PostgreSQL is not running")
	}

	for _, ext := range extensions {
		ext = strings.TrimSpace(ext)
		if ext == "" {
			continue
		}

		extName := registry.SQLName(ext)

		if err := p.installSingleExtension(ext, extName); err != nil {
			return fmt.Errorf("failed to install extension %s: %w", ext, err)
		}
	}

	return nil
}

// installSingleExtension installs a single PostgreSQL extension with special handling
func (p *Postgres) installSingleExtension(originalName, extensionName string) error {
	psqlPath := filepath.Join(p.BinDir, "psql")
	dbName := "postgres"
	user := "postgres"
	host := "localhost"
	port := 5432

	// Use config values if available
	if p.Config != nil && p.Config.Port != 0 {
		port = p.Config.Port
	}

	// For localhost, generally no password needed with trust auth
	// No SuperuserPassword field available in PostgresConf

	switch originalName {
	case "pg_cron":
		// Install pg_cron with special permissions
		process := clicky.Exec(psqlPath, "-h", host, "-p", strconv.Itoa(port), "-U", user, "-d", dbName, "-c",
			"CREATE EXTENSION IF NOT EXISTS pg_cron CASCADE;").Run()

		if process.Err != nil {
			return fmt.Errorf("failed to create pg_cron extension: %w, output: %s", process.Err, process.Out())
		}

		// Grant usage on cron schema
		grantProcess := clicky.Exec(psqlPath, "-h", host, "-p", strconv.Itoa(port), "-U", user, "-d", dbName, "-c",
			"GRANT USAGE ON SCHEMA cron TO postgres;").Run()

		if grantProcess.Err != nil {
			// Non-fatal error for permission grant
			fmt.Printf("Warning: Failed to grant cron schema usage: %v\n", grantProcess.Err)
		}

	default:
		// Standard extension installation
		process := clicky.Exec(psqlPath, "-h", host, "-p", strconv.Itoa(port), "-U", user, "-d", dbName, "-c",
			fmt.Sprintf("CREATE EXTENSION IF NOT EXISTS %s CASCADE;", extensionName)).Run()

		if process.Err != nil {
			return fmt.Errorf("failed to create extension %s: %w, output: %s", extensionName, process.Err, process.Out())
		}
	}

	return nil
}

// ListInstalledExtensions returns a list of installed PostgreSQL extensions
func (p *Postgres) ListInstalledExtensions() ([]ExtensionInfo, error) {
	results, err := p.SQL("SELECT extname, extversion FROM pg_extension WHERE extname NOT IN ('plpgsql') ORDER BY extname;")
	if err != nil {
		return nil, fmt.Errorf("failed to list installed extensions: %w", err)
	}

	var extensions []ExtensionInfo
	for _, row := range results {
		if nameVal, ok := row["extname"]; ok {
			if versionVal, ok := row["extversion"]; ok {
				name := fmt.Sprintf("%v", nameVal)
				version := fmt.Sprintf("%v", versionVal)
				extensions = append(extensions, ExtensionInfo{
					Name:    name,
					Version: version,
				})
			}
		}
	}

	return extensions, nil
}

// GenerateExtensionSQL generates an idempotent SQL file for installing an extension
func (p *Postgres) GenerateExtensionSQL(extensionName string, outputDir string) error {
	if extensionName == "" {
		return fmt.Errorf("extension name is required")
	}
	if outputDir == "" {
		outputDir = "/docker-entrypoint-initdb.d"
	}

	sqlExtName := catalog.GetDefaultRegistry().SQLName(extensionName)
	var sqlContent string
	switch extensionName {
	case "pg_cron":
		sqlContent = fmt.Sprintf(`-- Auto-generated SQL for %s extension
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_extension WHERE extname = '%s') THEN
    CREATE EXTENSION %s CASCADE;
    GRANT USAGE ON SCHEMA cron TO postgres;
  END IF;
END $$;
`, extensionName, sqlExtName, sqlExtName)

	default:
		sqlContent = fmt.Sprintf(`-- Auto-generated SQL for %s extension
CREATE EXTENSION IF NOT EXISTS %s CASCADE;
`, extensionName, sqlExtName)
	}

	outputPath := filepath.Join(outputDir, extensionName+".sql")
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		return fmt.Errorf("failed to create output directory: %w", err)
	}

	if err := os.WriteFile(outputPath, []byte(sqlContent), 0644); err != nil {
		return fmt.Errorf("failed to write SQL file: %w", err)
	}

	clicky.Infof("Generated SQL file: %s", outputPath)
	return nil
}

// MergeSharedPreloadLibraries merges an extension into shared_preload_libraries in postgresql.extensions.conf
func (p *Postgres) MergeSharedPreloadLibraries(extensionName string) error {
	// Extensions that need to be in shared_preload_libraries
	preloadExtensions := map[string]bool{
		"pg_stat_statements": true,
		"pg_tle":             true,
		"pg_cron":            true,
		"pgaudit":            true,
		"pg_stat_monitor":    true,
	}

	// Check if this extension needs preloading
	if !preloadExtensions[extensionName] {
		return nil
	}

	if p.DataDir == "" {
		return fmt.Errorf("data directory not set")
	}

	tuneConfPath := filepath.Join(p.DataDir, "postgresql.extensions.conf")

	// Read existing config or create empty
	var existingContent string
	content, err := os.ReadFile(tuneConfPath)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to read postgresql.extensions.conf: %w", err)
	}
	existingContent = string(content)

	// Parse existing shared_preload_libraries
	var existingLibs []string
	lines := strings.Split(existingContent, "\n")
	var foundLine int = -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "shared_preload_libraries") && !strings.HasPrefix(trimmed, "#") {
			foundLine = i
			// Extract the value
			parts := strings.SplitN(trimmed, "=", 2)
			if len(parts) == 2 {
				value := strings.TrimSpace(parts[1])
				// Remove quotes
				value = strings.Trim(value, "'\"")
				// Split by comma
				for _, lib := range strings.Split(value, ",") {
					lib = strings.TrimSpace(lib)
					if lib != "" {
						existingLibs = append(existingLibs, lib)
					}
				}
			}
			break
		}
	}

	// Check if extension already in list
	for _, lib := range existingLibs {
		if lib == extensionName {
			clicky.Infof("Extension %s already in shared_preload_libraries", extensionName)
			return nil
		}
	}

	// Add the new extension
	existingLibs = append(existingLibs, extensionName)

	// Build new line
	newLine := fmt.Sprintf("shared_preload_libraries = '%s'", strings.Join(existingLibs, ","))

	// Update or add the line
	if foundLine >= 0 {
		lines[foundLine] = newLine
	} else {
		lines = append(lines, newLine)
	}

	// Write back
	newContent := strings.Join(lines, "\n")
	if err := os.WriteFile(tuneConfPath, []byte(newContent), 0644); err != nil {
		return fmt.Errorf("failed to write postgresql.extensions.conf: %w", err)
	}

	return config.EnsureIncludeDirective(filepath.Join(p.DataDir, "postgresql.conf"), "postgresql.extensions.conf")
}
