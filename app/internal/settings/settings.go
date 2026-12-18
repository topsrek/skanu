// Package settings holds keys and model names (core.Settings). A value set in
// the app wins over the environment, the environment wins over the default.
package settings

import (
	"database/sql"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"skanu/app/internal/core"
)

// Def describes one setting. Allowed, when set, lists the only stored values.
type Def struct {
	Key     string
	Env     string
	Default string
	Secret  bool
	Allowed []string
}

// Defs is the fixed list of settings, in display order.
var Defs = []Def{
	{Key: core.SettingLiquidAPIKey, Env: "LIQUID_API_KEY", Secret: true},
	{Key: core.SettingLiquidBaseURL, Env: "LIQUID_BASE_URL", Default: "https://api.liquid.ai"},
	{Key: core.SettingVisionModel, Env: "SKANU_VISION_MODEL", Default: "d1.3-ultra"},
	{Key: core.SettingOCRModel, Env: "SKANU_OCR_MODEL", Default: "lfm3-vl-2b"},
	{Key: core.SettingLLMBaseURL, Env: "SKANU_LLM_BASE_URL", Default: "https://api.x.ai/v1"},
	{Key: core.SettingLLMAPIKey, Env: "SKANU_LLM_API_KEY", Secret: true},
	{Key: core.SettingLLMModel, Env: "SKANU_LLM_MODEL"},
	{Key: core.SettingInvoiceRegion, Env: "SKANU_RECHNUNGS_REGION", Default: "AT", Allowed: []string{"AT", "DE", "CH", "EU", "US"}},
	{Key: core.SettingReprocessSchedule},
}

// baseOf names the address a key belongs to.
var baseOf = map[string]string{core.SettingLiquidAPIKey: core.SettingLiquidBaseURL, core.SettingLLMAPIKey: core.SettingLLMBaseURL}

// KeyOf returns the key that belongs to a base address, empty if key is none.
func KeyOf(base string) string {
	for k, b := range baseOf {
		if b == base {
			return k
		}
	}
	return ""
}

func def(key string) (Def, bool) {
	for _, d := range Defs {
		if d.Key == key {
			return d, true
		}
	}
	return Def{}, false
}

// Store implements core.Settings on app.db.
type Store struct {
	db    *sql.DB
	mu    sync.RWMutex
	cache map[string]string
}

func New(db *sql.DB) (*Store, error) {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at TEXT NOT NULL)`); err != nil {
		return nil, err
	}
	s := &Store{db: db, cache: map[string]string{}}
	rows, err := db.Query(`SELECT key, value FROM app_settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		s.cache[k] = v
	}
	return s, rows.Err()
}

// Get returns the effective value: app, then environment, then default.
func (s *Store) Get(key string) string {
	v, _ := s.Lookup(key)
	return v
}

// Lookup also tells where the value comes from: "app", "umgebung", "vorgabe" or "".
func (s *Store) Lookup(key string) (value, source string) {
	s.mu.RLock()
	v := s.cache[key]
	s.mu.RUnlock()
	if v != "" {
		return v, "app"
	}
	d, ok := def(key)
	if !ok {
		return "", ""
	}
	// A key from the environment belongs to the address from the environment.
	// If the address was changed in the app, the key must be entered there too;
	// otherwise it would be sent to a server it was never meant for.
	if base, paired := baseOf[key]; paired {
		s.mu.RLock()
		changed := s.cache[base] != ""
		s.mu.RUnlock()
		if changed {
			return "", ""
		}
	}
	if d.Env != "" {
		if e := strings.TrimSpace(os.Getenv(d.Env)); e != "" {
			return e, "umgebung"
		}
	}
	if d.Default != "" {
		return d.Default, "vorgabe"
	}
	return "", ""
}

// Set stores a value in the app; an empty value removes it, so environment
// and default apply again. Unknown keys are refused.
func (s *Store) Set(key, value string) error {
	return s.SetBatch(map[string]string{key: value})
}

// SetBatch applies all updates atomically in one transaction and updates the
// in-memory cache only after commit succeeds.
func (s *Store) SetBatch(updates map[string]string) error {
	if len(updates) == 0 {
		return nil
	}
	clean := make(map[string]string, len(updates))
	for k, v := range updates {
		if _, ok := def(k); !ok {
			return fmt.Errorf("unbekannte Einstellung: %s", k)
		}
		canon, ok := Canonical(k, strings.TrimSpace(v))
		if !ok {
			return fmt.Errorf("unerlaubter Wert für %s", k)
		}
		clean[k] = canon
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for k, v := range clean {
		if v == "" {
			if _, err := tx.Exec(`DELETE FROM app_settings WHERE key = ?`, k); err != nil {
				_ = tx.Rollback()
				return err
			}
			continue
		}
		if _, err := tx.Exec(`INSERT INTO app_settings (key, value, updated_at) VALUES (?,?,?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
			k, v, now); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for k, v := range clean {
		if v == "" {
			delete(s.cache, k)
		} else {
			s.cache[k] = v
		}
	}
	return nil
}

// Canonical returns the stored form of value. An empty value clears the setting.
// Unknown keys and values outside Allowed are refused.
func Canonical(key, value string) (string, bool) {
	d, ok := def(key)
	if !ok {
		return "", false
	}
	value = strings.TrimSpace(value)
	if value == "" || len(d.Allowed) == 0 {
		return value, true
	}
	for _, a := range d.Allowed {
		if strings.EqualFold(value, a) {
			return a, true
		}
	}
	return "", false
}

// Mask hides a secret except for its last four characters.
func Mask(v string) string {
	if v == "" {
		return ""
	}
	r := []rune(v)
	if len(r) <= 4 {
		return "••••"
	}
	return "••••" + string(r[len(r)-4:])
}

// Shown returns the value as the settings page may display it.
func (s *Store) Shown(d Def) string {
	v := s.Get(d.Key)
	if d.Secret {
		return Mask(v)
	}
	return v
}
