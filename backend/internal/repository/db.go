package repository

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"backend/internal/config"
	"backend/internal/model"

	"github.com/glebarez/sqlite"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const (
	SettingAdminPasswordHash        = "admin_password_hash"
	SettingJWTSecret                = "jwt_secret"
	SettingDefaultListenAddr        = "default_listen_addr"
	SettingProbeTestURL             = "probe_test_url"
	SettingProbeDownloadURL         = "probe_download_url"
	SettingProbeTimeoutMs           = "probe_timeout_ms"
	SettingProbeDownloadTimeoutMs   = "probe_download_timeout_ms"
	SettingProbeConcurrency         = "probe_concurrency"
	SettingProbeDownloadConcurrency = "probe_download_concurrency"
	SettingPublicBaseURL            = "public_base_url"
)

// Store wraps the GORM SQLite database and provides typed helpers.
type Store struct {
	DB  *gorm.DB
	Cfg *config.Config
}

// Open initializes the pure-Go SQLite database, enables WAL & foreign keys, and runs migrations.
func Open(cfg *config.Config) (*Store, error) {
	if cfg.DBPath != ":memory:" && !strings.HasPrefix(cfg.DBPath, "file:") {
		dir := filepath.Dir(cfg.DBPath)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create db dir: %w", err)
			}
		}
	}

	dsn := cfg.DBPath
	if cfg.DBPath != ":memory:" && !strings.Contains(cfg.DBPath, "?") {
		dsn = cfg.DBPath + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	}

	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	if err := db.AutoMigrate(
		&model.Setting{},
		&model.Subscription{},
		&model.Node{},
		&model.NodeGroup{},
		&model.GroupNodeOverride{},
		&model.User{},
		&model.UserListener{},
		&model.PullLog{},
		&model.SystemLog{},
	); err != nil {
		return nil, fmt.Errorf("auto migrate: %w", err)
	}

	store := &Store{DB: db, Cfg: cfg}
	if err := store.ensureDefaults(); err != nil {
		return nil, err
	}
	return store, nil
}

func (s *Store) ensureDefaults() error {
	// Ensure admin password hash is synced from resolved ADMIN_PASSWORD (env > data/.env > generated)
	if strings.TrimSpace(s.Cfg.AdminPassword) != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(s.Cfg.AdminPassword), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		if serr := s.SetSetting(SettingAdminPasswordHash, string(hash)); serr != nil {
			return serr
		}
	}

	// Ensure JWT secret exists
	if s.Cfg.JWTSecret == "" {
		existing, err := s.GetSetting(SettingJWTSecret)
		if err != nil || existing == "" {
			buf := make([]byte, 32)
			if _, rerr := rand.Read(buf); rerr != nil {
				return rerr
			}
			secret := hex.EncodeToString(buf)
			if serr := s.SetSetting(SettingJWTSecret, secret); serr != nil {
				return serr
			}
			s.Cfg.JWTSecret = secret
		} else {
			s.Cfg.JWTSecret = existing
		}
	}

	defaults := map[string]string{
		SettingDefaultListenAddr:        s.Cfg.DefaultListenAddr,
		SettingProbeTestURL:             s.Cfg.ProbeTestURL,
		SettingProbeDownloadURL:         s.Cfg.ProbeDownloadURL,
		SettingProbeTimeoutMs:           strconv.Itoa(s.Cfg.ProbeTimeoutMs),
		SettingProbeDownloadTimeoutMs:   strconv.Itoa(s.Cfg.ProbeDownloadTimeoutMs),
		SettingProbeConcurrency:         strconv.Itoa(s.Cfg.ProbeConcurrency),
		SettingProbeDownloadConcurrency: strconv.Itoa(s.Cfg.ProbeDownloadConcurrency),
	}
	for k, v := range defaults {
		if cur, err := s.GetSetting(k); err != nil || cur == "" {
			_ = s.SetSetting(k, v)
		}
	}
	return nil
}

func (s *Store) GetSetting(key string) (string, error) {
	var st model.Setting
	err := s.DB.First(&st, "key = ?", key).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	return st.Value, err
}

func (s *Store) SetSetting(key, value string) error {
	st := model.Setting{Key: key, Value: value}
	return s.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
	}).Create(&st).Error
}

func (s *Store) GetAllSettings() (map[string]string, error) {
	var rows []model.Setting
	if err := s.DB.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r.Key] = r.Value
	}
	return out, nil
}

func (s *Store) GetSettingInt(key string, fallback int) int {
	val, err := s.GetSetting(key)
	if err != nil || val == "" {
		return fallback
	}
	n, err := strconv.Atoi(val)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

func (s *Store) IsAdminInitialized() bool {
	hash, err := s.GetSetting(SettingAdminPasswordHash)
	return err == nil && hash != ""
}

// SubscriptionNameMap returns subscription ID -> Name lookup.
func (s *Store) SubscriptionNameMap() map[uint]string {
	var subs []model.Subscription
	_ = s.DB.Select("id", "name").Find(&subs).Error
	m := make(map[uint]string, len(subs))
	for _, sub := range subs {
		m[sub.ID] = sub.Name
	}
	return m
}

// SubscriptionPrefixMap returns subscription ID -> NamePrefix lookup.
func (s *Store) SubscriptionPrefixMap() map[uint]string {
	var subs []model.Subscription
	_ = s.DB.Select("id", "name_prefix").Find(&subs).Error
	m := make(map[uint]string, len(subs))
	for _, sub := range subs {
		m[sub.ID] = strings.TrimSpace(sub.NamePrefix)
	}
	return m
}

// AddSystemLog records a unified operational log entry and keeps the most recent 1000 rows.
func (s *Store) AddSystemLog(entry model.SystemLog) {
	if len(entry.Meta) > 0 && entry.MetaJSON == "" {
		entry.SetMeta(entry.Meta)
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now()
	}
	if err := s.DB.Create(&entry).Error; err != nil {
		return
	}
	var total int64
	if err := s.DB.Model(&model.SystemLog{}).Count(&total).Error; err != nil || total <= 1000 {
		return
	}
	var cutoff model.SystemLog
	if err := s.DB.Order("id DESC").Offset(1000).Limit(1).First(&cutoff).Error; err == nil {
		_ = s.DB.Where("id <= ?", cutoff.ID).Delete(&model.SystemLog{}).Error
	}
}

// ListSystemLogs returns recent operational logs optionally filtered by category.
func (s *Store) ListSystemLogs(category string, limit int) []model.SystemLog {
	logs, _ := s.ListSystemLogsPage(category, 1, limit)
	return logs
}

// ListSystemLogsPage returns paginated operational logs and total count filtered by category.
func (s *Store) ListSystemLogsPage(category string, page, pageSize int) ([]model.SystemLog, int64) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 50
	}
	if pageSize > 200 {
		pageSize = 200
	}
	q := s.DB.Model(&model.SystemLog{})
	if category != "" && category != "all" {
		q = q.Where("category = ?", category)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return []model.SystemLog{}, 0
	}
	var logs []model.SystemLog
	offset := (page - 1) * pageSize
	_ = q.Order("created_at DESC, id DESC").Offset(offset).Limit(pageSize).Find(&logs).Error
	for i := range logs {
		logs[i].Hydrate()
	}
	if logs == nil {
		logs = []model.SystemLog{}
	}
	return logs, total
}
