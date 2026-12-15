package extensions

import (
	"fmt"
	"os"
	"strings"

	"github.com/flanksource/postgres/pkg"
)

// Extension represents a PostgreSQL extension configuration
type Extension struct {
	Name        string  `json:"name"`        // Extension package name
	SQLName     string  `json:"sql_name"`    // SQL name used in CREATE EXTENSION
	Description string  `json:"description"` // Brief description
	Required    bool    `json:"required"`    // Whether this extension is required
	MinVersion  float32 `json:"min_version"` // Minimum PostgreSQL version required
	Available   bool    `json:"available"`   // Whether extension files are available
	Installed   bool    `json:"installed"`   // Whether extension is installed in database

	Install     func(p pkg.Postgres) error
	IsInstalled func(p pkg.Postgres) bool
	Health      func(p pkg.Postgres) error
}

// Registry holds the extension registry
type Registry struct {
	extensions map[string]*Extension
}

// NewRegistry creates a new extension registry
func NewRegistry() *Registry {
	return &Registry{
		extensions: make(map[string]*Extension),
	}
}

// GetDefaultRegistry returns the default extension registry with built-in extensions
func GetDefaultRegistry() *Registry {
	registry := NewRegistry()

	registry.Register(&Extension{Name: "kyber", SQLName: "kyber", Description: "Reactive SQL queries", MinVersion: 14})
	registry.Register(&Extension{Name: "pg_stat_statements", SQLName: "pg_stat_statements", Description: "Statement statistics"})
	registry.Register(&Extension{Name: "pg_partman", SQLName: "pg_partman", Description: "Partition maintenance"})
	registry.Register(&Extension{
		Name:        "pgvector",
		SQLName:     "vector",
		Description: "Open-source vector similarity search for PostgreSQL",
		Required:    false,
		MinVersion:  12.0,
	})

	registry.Register(&Extension{
		Name:        "pgsodium",
		SQLName:     "pgsodium",
		Description: "Modern cryptography for PostgreSQL using libsodium",
		Required:    false,
		MinVersion:  12.0,
	})

	registry.Register(&Extension{
		Name:        "pgjwt",
		SQLName:     "pgjwt",
		Description: "PostgreSQL implementation of JSON Web Tokens",
		Required:    false,
		MinVersion:  9.5,
	})

	registry.Register(&Extension{
		Name:        "pgaudit",
		SQLName:     "pgaudit",
		Description: "PostgreSQL audit logging extension",
		Required:    false,
		MinVersion:  9.5,
	})

	registry.Register(&Extension{
		Name:        "pg_tle",
		SQLName:     "pg_tle",
		Description: "Trusted Language Extensions for PostgreSQL",
		Required:    false,
		MinVersion:  13.0,
	})

	registry.Register(&Extension{
		Name:        "pg_stat_monitor",
		SQLName:     "pg_stat_monitor",
		Description: "Query performance monitoring tool for PostgreSQL",
		Required:    false,
		MinVersion:  11.0,
	})

	registry.Register(&Extension{
		Name:        "pg_repack",
		SQLName:     "pg_repack",
		Description: "Reorganize tables in PostgreSQL databases with minimal locks",
		Required:    false,
		MinVersion:  9.2,
	})

	registry.Register(&Extension{
		Name:        "pg_plan_filter",
		SQLName:     "pg_plan_filter",
		Description: "Planner hint extension for PostgreSQL",
		Required:    false,
		MinVersion:  10.0,
	})

	registry.Register(&Extension{
		Name:        "pg_net",
		SQLName:     "pg_net",
		Description: "Async HTTP/FTP client for PostgreSQL",
		Required:    false,
		MinVersion:  12.0,
	})

	registry.Register(&Extension{
		Name:        "pg_jsonschema",
		SQLName:     "pg_jsonschema",
		Description: "JSON schema validation for PostgreSQL",
		Required:    false,
		MinVersion:  12.0,
	})

	registry.Register(&Extension{
		Name:        "pg_hashids",
		SQLName:     "pg_hashids",
		Description: "Generate short unique ids from integers",
		Required:    false,
		MinVersion:  11.0,
	})

	registry.Register(&Extension{
		Name:        "pg_cron",
		SQLName:     "pg_cron",
		Description: "Simple cron-based job scheduler for PostgreSQL",
		Required:    false,
		MinVersion:  10.0,
	})

	registry.Register(&Extension{
		Name:        "pg_safeupdate",
		SQLName:     "safeupdate",
		Description: "Require WHERE clause in UPDATE and DELETE commands",
		Required:    false,
		MinVersion:  9.5,
	})

	registry.Register(&Extension{
		Name:        "index_advisor",
		SQLName:     "index_advisor",
		Description: "Query performance index recommendations",
		Required:    false,
		MinVersion:  12.0,
	})

	registry.Register(&Extension{
		Name:        "wal2json",
		SQLName:     "wal2json",
		Description: "JSON output plugin for logical decoding",
		Required:    false,
		MinVersion:  9.4,
	})

	registry.Register(&Extension{
		Name:        "hypopg",
		SQLName:     "hypopg",
		Description: "Hypothetical indexes for PostgreSQL",
		Required:    false,
		MinVersion:  9.2,
	})

	return registry
}

// Register adds an extension to the registry
func (r *Registry) Register(ext *Extension) {
	r.extensions[ext.Name] = ext
}

// Get retrieves an extension by name
func (r *Registry) Get(name string) (*Extension, bool) {
	ext, exists := r.extensions[name]
	return ext, exists
}

// GetBySQL retrieves an extension by its SQL name
func (r *Registry) GetBySQL(sqlName string) (*Extension, bool) {
	for _, ext := range r.extensions {
		if ext.SQLName == sqlName {
			return ext, true
		}
	}
	return nil, false
}

// List returns all registered extensions
func (r *Registry) List() []*Extension {
	extensions := make([]*Extension, 0, len(r.extensions))
	for _, ext := range r.extensions {
		extensions = append(extensions, ext)
	}
	return extensions
}

// ParseFromEnvironment parses the POSTGRES_EXTENSIONS environment variable
// and returns a list of extensions with their status updated
func (r *Registry) ParseFromEnvironment(major int) ([]*Extension, error) {
	extensionsEnv := os.Getenv("POSTGRES_EXTENSIONS")
	if extensionsEnv == "" {
		return []*Extension{}, nil
	}

	extensionNames := strings.Split(extensionsEnv, ",")
	var result []*Extension

	for _, name := range extensionNames {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}

		ext, exists := r.Get(name)
		if !exists {
			// Create unknown extension entry
			ext = &Extension{
				Name:        name,
				SQLName:     name, // Default to same name
				Description: "Unknown extension",
				Required:    true, // Configured extensions are considered required
				MinVersion:  0,
			}
		} else {
			// Create a copy to avoid modifying the registry
			extCopy := *ext
			ext = &extCopy
			ext.Required = true // Configured extensions are required
		}

		// Update availability and installation status
		var err error
		ext.Available, err = r.Available(name, major)
		if err != nil {
			return nil, err
		}

		result = append(result, ext)
	}

	return result, nil
}

func (r *Registry) SQLName(name string) string {
	if ext, ok := r.Get(name); ok {
		return ext.SQLName
	}
	return name
}

func (r *Registry) Available(name string, major int) (bool, error) {
	path := fmt.Sprintf("/usr/share/postgresql/%d/extension/%s.control", major, r.SQLName(name))
	_, err := os.Stat(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}

// GetRequiredExtensions returns only the extensions marked as required
func (r *Registry) GetRequiredExtensions(extensions []*Extension) []*Extension {
	var required []*Extension
	for _, ext := range extensions {
		if ext.Required {
			required = append(required, ext)
		}
	}
	return required
}

// GetMissingExtensions returns extensions that are required but not available
func (r *Registry) GetMissingExtensions(extensions []*Extension) []*Extension {
	var missing []*Extension
	for _, ext := range extensions {
		if ext.Required && !ext.Available {
			missing = append(missing, ext)
		}
	}
	return missing
}

// GetUninstalledExtensions returns extensions that are available but not installed
func (r *Registry) GetUninstalledExtensions(extensions []*Extension) []*Extension {
	var uninstalled []*Extension
	for _, ext := range extensions {
		if ext.Available && !ext.Installed {
			uninstalled = append(uninstalled, ext)
		}
	}
	return uninstalled
}

// ValidatePostgreSQLVersion checks if extensions are compatible with PostgreSQL version
func (r *Registry) ValidatePostgreSQLVersion(extensions []*Extension, pgVersion float32) []string {
	var warnings []string
	for _, ext := range extensions {
		if ext.MinVersion > 0 && pgVersion < ext.MinVersion {
			warnings = append(warnings, fmt.Sprintf(
				"Extension %s requires PostgreSQL %.1f or higher (current: %.1f)",
				ext.Name, ext.MinVersion, pgVersion))
		}
	}
	return warnings
}
