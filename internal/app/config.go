package app

import (
	"os"
	"path/filepath"
	"strings"
)

const defaultListenAddress = "127.0.0.1:5000"

// Config contains the runtime paths and listener settings used by the server.
type Config struct {
	DataDir        string
	LegacyDataDirs []string
	WebDir         string
	ListenAddress  string
	BasePath       string
	SessionSecret  string

	// InitialAdminPassword is used when initializing a brand-new database or
	// rotating the public legacy default password. When empty, a random
	// one-time password is generated and logged.
	InitialAdminPassword string
}

// LoadConfig reads the service configuration from environment variables.
func LoadConfig() Config {
	webDir := strings.TrimSpace(os.Getenv("BABY_TRACKER_WEB_DIR"))
	if webDir == "" {
		webDir = "."
	}
	dataDir := strings.TrimSpace(os.Getenv("BABY_TRACKER_DATA_DIR"))
	if dataDir == "" {
		dataDir = filepath.Join(".", "data")
	}
	var legacyDataDirs []string
	if legacyDataDir := strings.TrimSpace(os.Getenv("BABY_TRACKER_LEGACY_DATA_DIR")); legacyDataDir != "" {
		legacyDataDirs = append(legacyDataDirs, legacyDataDir)
	}
	listenAddress := strings.TrimSpace(os.Getenv("BABY_TRACKER_LISTEN_ADDRESS"))
	if listenAddress == "" {
		if port := strings.TrimSpace(os.Getenv("PORT")); port != "" {
			listenAddress = ":" + port
		} else {
			listenAddress = defaultListenAddress
		}
	}
	basePath := normalizePath(os.Getenv("BABY_TRACKER_BASE_PATH"))
	if basePath == "/" {
		basePath = ""
	}

	return Config{
		DataDir:              dataDir,
		LegacyDataDirs:       legacyDataDirs,
		WebDir:               webDir,
		ListenAddress:        listenAddress,
		BasePath:             strings.TrimRight(basePath, "/"),
		SessionSecret:        strings.TrimSpace(os.Getenv("SECRET_KEY")),
		InitialAdminPassword: os.Getenv("BABY_TRACKER_ADMIN_PASSWORD"),
	}
}
