package server

import (
	"crypto/md5"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/flanksource/clicky"
	"github.com/flanksource/clicky/api"
	"github.com/flanksource/commons/text"
	"github.com/flanksource/postgres/pkg/config"
	"github.com/flanksource/postgres/pkg/sysinfo"
)

type WalInfo struct {
	LSN           string `json:"lsn"`
	LastFile      string `json:"last_file"`
	Size          int64  `json:"size" pretty:"format=bytes"`
	ArchivedCount int    `json:"archived_count"`
	ArchivedSize  int64  `json:"archived_size" pretty:"format=bytes"`
}

type Checkpoint struct {
	Last         time.Time `json:"last"`
	RedoLSN      string    `json:"redo_lsn"`
	BytesWritten int64     `json:"bytes_written" pretty:"bytes"`
}

type DataDirFileInfo struct {
	Name     string    `json:"name"`
	Path     string    `json:"path"`
	Size     int64     `json:"size"`
	MD5      string    `json:"md5"`
	Modified time.Time `json:"modified"`
}

type DataDirTree struct {
	Label string            `json:"label"`
	Path  string            `json:"path"`
	Files []DataDirFileInfo `json:"files"`
}

type PostgresInfo struct {
	// e.g. 16 or 17
	VersionNumber int                `json:"version"`
	VersionInfo   string             `json:"version_info"`
	Running       bool               `json:"running"`
	DataDirectory string             `json:"data_dir"`
	BinDir        string             `json:"bin_dir"`
	ListenAddress string             `json:"listen_address"`
	Port          int                `json:"port"`
	System        sysinfo.SystemInfo `json:"system,omitempty"`

	// Configuration from disk (postgresql.conf + postgres.auto.conf)
	Files map[string]config.Conf `json:"conf_files,omitempty"`

	MergedConf config.Conf `json:"merged_conf,omitempty"`

	// Runtime configuration from running instance (only populated if running)
	RuntimeConf config.Conf `json:"runtime_conf,omitempty"`

	// Size of folders on disk
	DataSize int64 `json:"data_size" pretty:"format=bytes"`
	// Size of all DBs combined
	DBSize int64 `json:"db_size" pretty:"format=bytes"`

	// Data directory files tree
	DataDir string `json:"data_dir_tree,omitempty" `

	// pg_controldata
	ClusterState     string     `json:"cluster_state"`
	SystemIdentifier string     `json:"system_identifier"`
	FullVersion      string     `json:"full_version"`
	WalInfo          WalInfo    `json:"wal_info,omitempty"`
	Checkpoint       Checkpoint `json:"checkpoint,omitempty"`
}

func calculateDirectorySize(dirPath string) (int64, error) {
	var totalSize int64

	err := filepath.Walk(dirPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if !info.IsDir() {
			totalSize += info.Size()
		}
		return nil
	})

	if err != nil && os.IsNotExist(err) {
		return 0, nil
	}

	return totalSize, err
}

// calculateDBDirectorySize calculates database size from data directory
// Excludes temporary files, WAL, backups, and other non-database directories
func calculateDBDirectorySize(dataDir string) (int64, error) {
	var totalSize int64

	// Directories to exclude from DB size calculation
	excludeDirs := map[string]bool{
		"pg_wal":       true, // WAL files
		"backups":      true, // Backup directories
		"upgrades":     true, // Upgrade staging
		"pg_replslot":  true, // Replication slots
		"pg_stat_tmp":  true, // Temporary stats
		"pg_subtrans":  true, // Subtransaction status (not DB data)
		"pg_snapshots": true, // Transaction snapshots
		"pg_dynshmem":  true, // Dynamic shared memory
	}

	err := filepath.Walk(dataDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // Skip errors
		}

		// Check if this path is under an excluded directory
		relPath, err := filepath.Rel(dataDir, path)
		if err != nil {
			return nil
		}

		// Get top-level directory
		parts := strings.Split(relPath, string(filepath.Separator))
		if len(parts) > 0 {
			topDir := parts[0]
			if excludeDirs[topDir] {
				if info.IsDir() && path != dataDir {
					return filepath.SkipDir
				}
				return nil
			}
		}

		if !info.IsDir() {
			totalSize += info.Size()
		}
		return nil
	})

	if err != nil && os.IsNotExist(err) {
		return 0, nil
	}

	return totalSize, err
}

// Pretty implements the api.Text formatting for DataDirFileInfo
func (f *DataDirFileInfo) Pretty() api.Text {
	var icon string
	ext := strings.ToLower(filepath.Ext(f.Name))
	switch ext {
	case ".conf":
		icon = "📄"
	case ".opts":
		icon = "🔧"
	case ".pid":
		icon = "🔴"
	default:
		icon = "📋"
	}

	relTime := formatRelativeTime(f.Modified)
	sizeStr := text.HumanizeBytes(uint64(f.Size))

	content := fmt.Sprintf("%s %s  %s  %s  %s",
		icon,
		f.Name,
		sizeStr,
		f.MD5,
		relTime,
	)

	return api.Text{Content: content}
}

// GetChildren implements TreeNode interface for DataDirFileInfo
func (f *DataDirFileInfo) GetChildren() []api.TreeNode {
	return nil
}

// Pretty implements the api.Text formatting for DataDirTree
func (d *DataDirTree) Pretty() api.Text {
	return api.Text{
		Content: fmt.Sprintf("📁 %s (%s)", d.Label, d.Path),
		Style:   "bold",
	}
}

// GetChildren implements TreeNode interface for DataDirTree
func (d *DataDirTree) GetChildren() []api.TreeNode {
	children := make([]api.TreeNode, len(d.Files))
	for i := range d.Files {
		children[i] = &d.Files[i]
	}
	return children
}

// calculateMD5 calculates the MD5 hash of a file and returns first 8 chars
func calculateMD5(filepath string) (string, error) {
	file, err := os.Open(filepath)
	if err != nil {
		return "", err
	}
	defer file.Close()

	hash := md5.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}

	return fmt.Sprintf("%x", hash.Sum(nil))[:8], nil
}

// scanDataDirFiles scans the data directory for configuration and metadata files
func scanDataDirFiles(dataDir string) (*DataDirTree, error) {
	tree := &DataDirTree{
		Label: "Data Directory",
		Path:  dataDir,
		Files: []DataDirFileInfo{},
	}

	patterns := []string{"*.conf", "*.opts", "*.pid"}

	for _, pattern := range patterns {
		matches, err := filepath.Glob(filepath.Join(dataDir, pattern))
		if err != nil {
			continue
		}

		for _, match := range matches {
			info, err := os.Stat(match)
			if err != nil {
				continue
			}

			md5Hash, err := calculateMD5(match)
			if err != nil {
				md5Hash = "error"
			}

			fileInfo := DataDirFileInfo{
				Name:     filepath.Base(match),
				Path:     match,
				Size:     info.Size(),
				MD5:      md5Hash,
				Modified: info.ModTime(),
			}

			tree.Files = append(tree.Files, fileInfo)
		}
	}

	return tree, nil
}

func (p *Postgres) Info() (*PostgresInfo, error) {
	if err := p.ensureBinDir(); err != nil {
		return nil, fmt.Errorf("failed to resolve binary directory: %w", err)
	}

	info := &PostgresInfo{
		DataDirectory: p.DataDir,
		BinDir:        p.BinDir,
	}

	version, err := p.DetectVersion()
	if err == nil {
		info.VersionNumber = version
		pgVersion := p.GetVersion()
		info.VersionInfo = string(pgVersion)

		// Get full version string from postgres --version
		fullVersion := p.GetFullVersion()
		if fullVersion != "" {
			info.FullVersion = fullVersion
		}
	}

	info.Running = p.IsRunning()

	auto, _ := config.LoadConfFile(filepath.Join(p.DataDir, "postgresql.auto.conf"))
	tune, _ := config.LoadConfFile(filepath.Join(p.DataDir, "postgresql.tune.conf"))
	mainConf, _ := config.LoadConfFile(filepath.Join(p.DataDir, "postgresql.conf"))

	info.Files = map[string]config.Conf{
		"postgresql.conf":      mainConf,
		"postgresql.auto.conf": auto,
		"postgresql.tune.conf": tune,
	}
	info.MergedConf = mainConf.MergeFrom(tune.MergeFrom(auto))

	if info.Running {
		if runtimeConf, err := p.GetCurrentConf(); err == nil {
			info.RuntimeConf = runtimeConf.ToConf()
		}
	}

	if walSize, err := calculateDirectorySize(filepath.Join(p.DataDir, "pg_wal")); err == nil {
		info.WalInfo.Size = walSize
	}

	if dataSize, err := calculateDirectorySize(p.DataDir); err == nil {
		info.DataSize = dataSize
	}

	// Try to get DB size from SQL query if running
	if info.Running {
		if results, err := p.SQL("SELECT SUM(pg_database_size(datname))::bigint FROM pg_database"); err == nil && len(results) > 0 {
			if sumVal, ok := results[0]["sum"]; ok && sumVal != nil {
				switch v := sumVal.(type) {
				case int64:
					info.DBSize = v
				case int:
					info.DBSize = int64(v)
				case float64:
					info.DBSize = int64(v)
				}
			}
		}
	}

	// Fallback: calculate from data directory when not running or query failed
	if info.DBSize == 0 {
		if dbSize, err := calculateDBDirectorySize(p.DataDir); err == nil {
			info.DBSize = dbSize
		}
	}

	if controlData, err := p.GetControlData(); err == nil {
		info.ClusterState = controlData.DatabaseClusterState
		info.SystemIdentifier = controlData.DatabaseSystemIdentifier

		info.WalInfo.LSN = controlData.LatestCheckpointLocation

		info.Checkpoint = Checkpoint{
			Last:    controlData.LatestCheckpointTime,
			RedoLSN: controlData.LatestCheckpointREDOLocation,
		}
	}

	if sysInfo, err := sysinfo.DetectSystemInfo(); err == nil {
		info.System = *sysInfo
	}

	if dataDirFiles, err := scanDataDirFiles(p.DataDir); err == nil {
		info.DataDir = clicky.MustFormat(dataDirFiles, clicky.FormatOptions{Pretty: true, Tree: true})
	}

	return info, nil
}

func formatRelativeTime(t time.Time) string {
	elapsed := time.Since(t)
	switch {
	case elapsed < time.Minute:
		return "just now"
	case elapsed < 2*time.Minute:
		return "1 min ago"
	case elapsed < time.Hour:
		return fmt.Sprintf("%d mins ago", elapsed/time.Minute)
	case elapsed < 2*time.Hour:
		return "1 hour ago"
	case elapsed < 24*time.Hour:
		return fmt.Sprintf("%d hours ago", elapsed/time.Hour)
	case elapsed < 48*time.Hour:
		return "yesterday"
	default:
		return fmt.Sprintf("%d days ago", elapsed/(24*time.Hour))
	}
}
