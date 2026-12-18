package core

import (
	"os"
	"strings"
)

// DefaultAppVersion is the version stamped onto every document the app files,
// unless SKANU_APP_VERSION overrides it.
const DefaultAppVersion = "0.9.0"

// SettingReprocessSchedule is the JSON time plan for Neu-Erfassung, stored
// through the settings store.
const SettingReprocessSchedule = "reprocess_schedule"

// AppVersion returns SKANU_APP_VERSION when it is set, otherwise DefaultAppVersion.
func AppVersion() string {
	if v := strings.TrimSpace(os.Getenv("SKANU_APP_VERSION")); v != "" {
		return v
	}
	return DefaultAppVersion
}
