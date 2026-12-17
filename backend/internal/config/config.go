package config

import (
	"bufio"
	"crypto/rand"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Version is the application semantic version (overridden at build time via -ldflags).
var Version = "1.0.0"

// Config holds startup configuration loaded from environment variables (with env.<APP_ENV> fallback).
type Config struct {
	AppEnv                   string
	Port                     string
	DBPath                   string
	LogPath                  string
	LogLevel                 string
	DataEnvPath              string
	AdminPassword            string
	AdminPasswordGenerated   bool
	JWTSecret                string
	MihomoBin                string
	DefaultListenAddr        string
	CORSOrigins              string
	ProbeTestURL             string
	ProbeDownloadURL         string
	ProbeTimeoutMs           int
	ProbeDownloadTimeoutMs   int
	ProbeConcurrency         int
	ProbeDownloadConcurrency int
	GinMode                  string
}

// Load reads configuration from process environment variables with env.<APP_ENV> fallback and defaults.
// Precedence: explicit process env > env.<APP_ENV> > built-in defaults.
func Load() *Config {
	appEnv := normalizeEnv(os.Getenv("APP_ENV"))
	fileVars := loadEnvFile(resolveEnvFilePath(appEnv))

	getVal := func(key, fallback string) string {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
		if v := strings.TrimSpace(fileVars[key]); v != "" {
			return v
		}
		return fallback
	}
	getIntVal := func(key string, fallback int) int {
		if raw := getVal(key, ""); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 {
				return n
			}
		}
		return fallback
	}

	defaultDB := "./data/sub.db"
	defaultGin := "release"
	defaultLogLevel := "info"
	defaultCORS := "*"
	if appEnv == "test" {
		defaultDB = "./data/sub-test.db"
		defaultGin = "debug"
		defaultLogLevel = "debug"
		defaultCORS = "http://127.0.0.1:7902,http://localhost:7902"
	}

	cfg := &Config{
		AppEnv:                   appEnv,
		Port:                     getVal("PORT", "7901"),
		DBPath:                   getVal("DB_PATH", defaultDB),
		LogPath:                  "./logs/main.log",
		LogLevel:                 normalizeLogLevel(getVal("LOG_LEVEL", defaultLogLevel), defaultLogLevel),
		DataEnvPath:              "./data/.env",
		JWTSecret:                getVal("JWT_SECRET", ""),
		MihomoBin:                getVal("MIHOMO_BIN", ""),
		DefaultListenAddr:        getVal("DEFAULT_LISTEN_ADDR", "127.0.0.1"),
		CORSOrigins:              getVal("CORS_ORIGINS", defaultCORS),
		ProbeTestURL:             getVal("PROBE_TEST_URL", "https://www.gstatic.com/generate_204"),
		ProbeDownloadURL:         getVal("PROBE_DOWNLOAD_URL", "https://speed.cloudflare.com/__down?bytes=5000000"),
		ProbeTimeoutMs:           getIntVal("PROBE_TIMEOUT_MS", 5000),
		ProbeDownloadTimeoutMs:   getIntVal("PROBE_DOWNLOAD_TIMEOUT_MS", 8000),
		ProbeConcurrency:         getIntVal("PROBE_CONCURRENCY", 10),
		ProbeDownloadConcurrency: getIntVal("PROBE_DOWNLOAD_CONCURRENCY", 2),
		GinMode:                  getVal("GIN_MODE", defaultGin),
	}
	if cfg.MihomoBin == "" {
		cfg.MihomoBin = ResolveMihomoBin("")
	}
	isTestExe := false
	if exePath, err := os.Executable(); err == nil {
		isTestExe = isTempGoBuildExe(exePath)
		cfg.DBPath = resolveDBPathForExe(cfg.DBPath, exePath)
		cfg.LogPath = resolveRelPathForExe(cfg.LogPath, exePath)
		cfg.DataEnvPath = resolveRelPathForExe(cfg.DataEnvPath, exePath)
	}
	cfg.AdminPassword, cfg.AdminPasswordGenerated = resolveAdminPasswordWithPersist(cfg.DataEnvPath, !isTestExe)
	return cfg
}

func normalizeEnv(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "prod", "production":
		return "prod"
	default:
		return "test"
	}
}

func normalizeLogLevel(raw, fallback string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return "debug"
	case "info":
		return "info"
	case "warn", "warning":
		return "warn"
	case "error":
		return "error"
	default:
		return fallback
	}
}

func resolveEnvFilePath(appEnv string) string {
	name := "env." + appEnv
	candidates := []string{
		name,
		filepath.Join("backend", name),
	}
	if exePath, err := os.Executable(); err == nil && !isTempGoBuildExe(exePath) {
		exeDir := filepath.Dir(exePath)
		candidates = append(candidates,
			filepath.Join(exeDir, name),
			filepath.Join(filepath.Dir(exeDir), name),
		)
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func resolveDBPathForExe(dbPath, exePath string) string {
	if dbPath == "" || dbPath == ":memory:" || strings.HasPrefix(dbPath, "file:") || filepath.IsAbs(dbPath) {
		return dbPath
	}
	return resolveRelPathForExe(dbPath, exePath)
}

func resolveRelPathForExe(relPath, exePath string) string {
	if relPath == "" || filepath.IsAbs(relPath) {
		return relPath
	}
	if exePath == "" || isTempGoBuildExe(exePath) {
		return relPath
	}
	return filepath.Join(filepath.Dir(exePath), relPath)
}

func isTempGoBuildExe(exePath string) bool {
	cleaned := filepath.Clean(exePath)
	tmpDir := filepath.Clean(os.TempDir())
	if tmpDir != "" && strings.HasPrefix(cleaned, tmpDir+string(filepath.Separator)) {
		return true
	}
	if strings.Contains(cleaned, string(filepath.Separator)+"go-build") {
		return true
	}
	base := filepath.Base(cleaned)
	return strings.HasSuffix(base, ".test") || strings.HasSuffix(base, ".test.exe")
}

func mihomoBinaryName() string {
	if runtime.GOOS == "windows" {
		return "mihomo.exe"
	}
	return "mihomo"
}

// AppMihomoBinPath returns the bin/mihomo path relative to the main binary directory (e.g. backend/bin/bin/mihomo).
func AppMihomoBinPath() string {
	if exePath, err := os.Executable(); err == nil {
		return appMihomoBinPathForExe(exePath)
	}
	return filepath.Join("bin", mihomoBinaryName())
}

func appMihomoBinPathForExe(exePath string) string {
	name := mihomoBinaryName()
	if exePath != "" && !isTempGoBuildExe(exePath) {
		return filepath.Join(filepath.Dir(exePath), "bin", name)
	}
	return filepath.Join("bin", name)
}

// ResolveMihomoBin searches for mihomo in explicit config, PATH, main-relative bin/mihomo, and standard system paths.
func ResolveMihomoBin(explicit string) string {
	name := mihomoBinaryName()
	candidates := []string{}
	if strings.TrimSpace(explicit) != "" {
		candidates = append(candidates, strings.TrimSpace(explicit))
	}
	if lp, err := exec.LookPath("mihomo"); err == nil {
		candidates = append(candidates, lp)
	}
	candidates = append(candidates,
		AppMihomoBinPath(),
		filepath.Join("bin", "bin", name),
		filepath.Join("bin", name),
		filepath.Join("backend", "bin", "bin", name),
		filepath.Join("backend", "bin", name),
		"/usr/local/bin/mihomo",
	)
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c
		}
	}
	return ""
}

func loadEnvFile(path string) map[string]string {
	out := map[string]string{}
	if path == "" {
		return out
	}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		val := strings.TrimSpace(line[idx+1:])
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		if key != "" {
			out[key] = val
		}
	}
	return out
}

func resolveAdminPassword(dataEnvPath string) (string, bool) {
	return resolveAdminPasswordWithPersist(dataEnvPath, true)
}

func resolveAdminPasswordWithPersist(dataEnvPath string, persist bool) (string, bool) {
	if v := strings.TrimSpace(os.Getenv("ADMIN_PASSWORD")); v != "" {
		return v, false
	}
	dataVars := loadEnvFile(dataEnvPath)
	if v := strings.TrimSpace(dataVars["ADMIN_PASSWORD"]); v != "" {
		return v, false
	}
	pwd := generateRandomPassword(8)
	if persist {
		_ = upsertEnvFileValue(dataEnvPath, "ADMIN_PASSWORD", pwd)
	}
	return pwd, true
}

func generateRandomPassword(length int) string {
	const charset = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	buf := make([]byte, length)
	max := big.NewInt(int64(len(charset)))
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			buf[i] = charset[i%len(charset)]
			continue
		}
		buf[i] = charset[n.Int64()]
	}
	return string(buf)
}

func upsertEnvFileValue(path, key, value string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var lines []string
	if raw, err := os.ReadFile(path); err == nil {
		lines = strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	}
	updated := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		trimmed = strings.TrimPrefix(trimmed, "export ")
		if idx := strings.IndexByte(trimmed, '='); idx > 0 {
			k := strings.TrimSpace(trimmed[:idx])
			if k == key {
				lines[i] = key + "=" + value
				updated = true
				break
			}
		}
	}
	if !updated {
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines[len(lines)-1] = key + "=" + value
		} else {
			lines = append(lines, key+"="+value)
		}
	}
	content := strings.Join(lines, "\n")
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	return os.WriteFile(path, []byte(content), 0o600)
}
