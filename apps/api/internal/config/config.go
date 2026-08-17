package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	Port           int
	DatabasePath   string
	MockAI         bool
	CursorAPIKey   string
	CursorModel    string
	CursorAPIBase  string
	RepoRoot       string
}

func Load() Config {
	root := findRepoRoot()
	_ = godotenv.Load(filepath.Join(root, ".env"))
	_ = godotenv.Load()

	port, _ := strconv.Atoi(envOr("PORT", "8787"))
	dbPath := envOr("DATABASE_PATH", "./data/dev-line.db")
	if !filepath.IsAbs(dbPath) {
		dbPath = filepath.Join(root, dbPath)
	}

	return Config{
		Port:          port,
		DatabasePath:  dbPath,
		MockAI:        strings.ToLower(envOr("MOCK_AI", "true")) != "false",
		CursorAPIKey:  strings.TrimSpace(os.Getenv("CURSOR_API_KEY")),
		CursorModel:   envOr("CURSOR_MODEL", "composer-2.5"),
		CursorAPIBase: strings.TrimRight(envOr("CURSOR_API_BASE", "https://api.cursor.com"), "/"),
		RepoRoot:      root,
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func findRepoRoot() string {
	wd, err := os.Getwd()
	if err != nil {
		return "."
	}
	dir := wd
	for {
		if _, err := os.Stat(filepath.Join(dir, "pnpm-workspace.yaml")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return wd
		}
		dir = parent
	}
}
