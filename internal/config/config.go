package config

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

// ErrCorruptConfig indicates the configuration file exists but cannot be parsed.
var ErrCorruptConfig = errors.New("config: file is corrupt")

// WindowState records the last known geometry of the main window so it can be
// restored on the next launch. It is nil until the window has been moved,
// resized or closed at least once.
//
// Units are deliberately asymmetric by platform convention: X/Y are raw
// screen pixels (the argument SetWindowPos takes), Width/Height are logical
// 96-DPI pixels (the unit Wails window options and WindowGetSize use).
type WindowState struct {
	X         int  `json:"x"`
	Y         int  `json:"y"`
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Maximised bool `json:"maximised"`
}

// AppConfig represents persisted application configuration.
type AppConfig struct {
	ActiveAccountID string       `json:"activeAccountId,omitempty"`
	CloseToTray     bool         `json:"closeToTray"`
	WindowState     *WindowState `json:"windowState,omitempty"`
	// AutoUpdate is opt-in: the app never downloads anything unless the user enables it.
	AutoUpdate bool `json:"autoUpdate"`
	// UpdateChannel is "stable" (default) or "nightly".
	UpdateChannel string `json:"updateChannel,omitempty"`
	// PrivacyBlur is the privacy blur section; nil when never written.
	PrivacyBlur *PrivacyBlurConfig `json:"privacyBlur,omitempty"`
	// SmartRAMSaver enables periodic background RAM trimming when system memory is high. Default true.
	SmartRAMSaver *bool `json:"smartRAMSaver,omitempty"`
	// DiskGuard clears regenerable caches when the disk is nearly full. Default false.
	DiskGuard *bool `json:"diskGuard,omitempty"`
	// HTTPPort is the localhost webhook port. Nil means DefaultHTTPPort.
	HTTPPort *int `json:"httpPort,omitempty"`
	// RESTAPIEnabled turns the localhost webhook on. Nil/false means off -
	// a local API that can send WhatsApp messages must be opt-in.
	RESTAPIEnabled *bool `json:"restApiEnabled,omitempty"`
	// AutoStartAtLogin starts the app when the user logs in. Default false.
	AutoStartAtLogin bool `json:"autoStartAtLogin"`
}

// DefaultHTTPPort is the localhost webhook port used when config.json does not set one.
const DefaultHTTPPort = 17890

// PrivacyBlurConfig holds the privacy blur settings. Its keys intentionally
// mirror the upstream engine's DEFAULT_SETTINGS names so the vendored engine
// and this store stay trivially comparable. All zero values are invalid in
// practice; use NormalizePrivacyBlurConfig.
type PrivacyBlurConfig struct {
	Enabled           bool                `json:"enabled"`
	PrivacyMode       string              `json:"privacyMode"` // "blur" | "redacted"
	BlurAmount        int                 `json:"blurAmount"`  // px, 1..10
	Animation         bool                `json:"animation"`
	AnimationDuration float64             `json:"animationDuration"` // seconds, 0.05..2
	InputOpacity      int                 `json:"inputOpacity"`      // 0..100
	UnblurLastN       bool                `json:"unblurLastN"`
	UnblurLastNCount  int                 `json:"unblurLastNCount"` // 1..10
	BlurAvatars       bool                `json:"blurAvatars"`
	BlurNames         bool                `json:"blurNames"`
	BlurPreviews      bool                `json:"blurPreviews"`
	BlurTextChats     bool                `json:"blurTextChats"`
	BlurStickers      bool                `json:"blurStickers"`
	BlurMediaPreview  bool                `json:"blurMediaPreview"`
	BlurMediaGallery  bool                `json:"blurMediaGallery"`
	BlurInput         bool                `json:"blurInput"`
	Schedule          PrivacyBlurSchedule `json:"schedule,omitempty"`
}

// PrivacyBlurSchedule drives automatic on/off of the blur master switch on a
// weekly schedule. Times are local "HH:MM" 24-hour. Days are Go weekday
// numbers: 0=Sunday … 6=Saturday. When Enabled is true the scheduler turns
// `enabled` on at each window's On and off at its Off on the selected days.
// After normalization Windows is non-empty, sorted by On and free of overlaps.
type PrivacyBlurSchedule struct {
	Enabled bool                `json:"enabled"`
	Windows []PrivacyBlurWindow `json:"windows"`
	Days    []int               `json:"days"`

	// LegacyOn and LegacyOff read configs written before multiple windows
	// existed. Normalization moves them into Windows and clears them.
	LegacyOn  string `json:"on,omitempty"`
	LegacyOff string `json:"off,omitempty"`
}

// PrivacyBlurWindow is one blur time range. Off < On runs past midnight;
// On == Off covers 24 hours.
type PrivacyBlurWindow struct {
	On  string `json:"on"`
	Off string `json:"off"`
}

// DefaultPrivacyBlurConfig is the out-of-the-box section: everything blurred,
// master switch off. The master switch never defaults on — a desktop client
// must not change what the user's screen shows uninvited.
func DefaultPrivacyBlurConfig() PrivacyBlurConfig {
	return PrivacyBlurConfig{
		Enabled:           false,
		PrivacyMode:       "blur",
		BlurAmount:        3,
		Animation:         true,
		AnimationDuration: 0.25,
		InputOpacity:      30,
		UnblurLastN:       false,
		UnblurLastNCount:  3,
		BlurAvatars:       true,
		BlurNames:         true,
		BlurPreviews:      true,
		BlurTextChats:     true,
		BlurStickers:      true,
		BlurMediaPreview:  true,
		BlurMediaGallery:  true,
		BlurInput:         true,
		Schedule: PrivacyBlurSchedule{
			Enabled: false,
			Windows: []PrivacyBlurWindow{{On: "09:00", Off: "17:00"}},
			Days:    []int{1, 2, 3, 4, 5},
		},
	}
}

// NormalizePrivacyBlurConfig clamps every numeric field and fixes the mode
// enum. Unknown modes fall back to "blur".
func NormalizePrivacyBlurConfig(c PrivacyBlurConfig) PrivacyBlurConfig {
	if c.PrivacyMode != "redacted" {
		c.PrivacyMode = "blur"
	}
	c.BlurAmount = clampInt(c.BlurAmount, 1, 10)
	c.InputOpacity = clampInt(c.InputOpacity, 0, 100)
	c.UnblurLastNCount = clampInt(c.UnblurLastNCount, 1, 10)
	switch {
	case c.AnimationDuration < 0.05:
		c.AnimationDuration = 0.05
	case c.AnimationDuration > 2:
		c.AnimationDuration = 2
	}
	c.Schedule = normalizeSchedule(c.Schedule)
	return c
}

// normalizeSchedule migrates and cleans the time windows, deduplicates and
// sorts Days (dropping out-of-range entries), and falls back to safe defaults.
// An active schedule with no valid days falls back to weekdays so it can never
// silently never fire.
func normalizeSchedule(s PrivacyBlurSchedule) PrivacyBlurSchedule {
	windows := s.Windows
	if len(windows) == 0 && (s.LegacyOn != "" || s.LegacyOff != "") {
		w := PrivacyBlurWindow{On: s.LegacyOn, Off: s.LegacyOff}
		if !validHHMM(w.On) {
			w.On = "09:00"
		}
		if !validHHMM(w.Off) {
			w.Off = "17:00"
		}
		windows = []PrivacyBlurWindow{w}
	}
	s.LegacyOn, s.LegacyOff = "", ""
	s.Windows = normalizeWindows(windows)
	days := make([]int, 0, len(s.Days))
	seen := make(map[int]bool, len(s.Days))
	for _, d := range s.Days {
		if d < 0 || d > 6 || seen[d] {
			continue
		}
		seen[d] = true
		days = append(days, d)
	}
	sort.Ints(days)
	if s.Enabled && len(days) == 0 {
		days = []int{1, 2, 3, 4, 5}
	}
	s.Days = days
	return s
}

// normalizeWindows drops windows with invalid times, sorts the rest by On and
// drops any window that overlaps an earlier one. The Settings page refuses
// overlaps before saving, so dropping only affects hand-edited configs. An
// empty result falls back to 09:00-17:00.
func normalizeWindows(in []PrivacyBlurWindow) []PrivacyBlurWindow {
	valid := make([]PrivacyBlurWindow, 0, len(in))
	for _, w := range in {
		if validHHMM(w.On) && validHHMM(w.Off) {
			valid = append(valid, w)
		}
	}
	// Zero-padded HH:MM sorts chronologically as text.
	sort.SliceStable(valid, func(i, j int) bool { return valid[i].On < valid[j].On })

	out := make([]PrivacyBlurWindow, 0, len(valid))
next:
	for _, w := range valid {
		for _, kept := range out {
			if windowsOverlap(kept, w) {
				continue next
			}
		}
		out = append(out, w)
	}
	if len(out) == 0 {
		out = append(out, PrivacyBlurWindow{On: "09:00", Off: "17:00"})
	}
	return out
}

// windowsOverlap compares two valid windows on a 24-hour circle, so the tail
// of an overnight window counts against early-morning windows. Windows that
// only touch (one's Off is the other's On) do not overlap.
func windowsOverlap(a, b PrivacyBlurWindow) bool {
	const day = 24 * 60
	aOn, bOn := minuteOfDay(a.On), minuteOfDay(b.On)
	length := func(on, off int) int {
		if off <= on {
			off += day
		}
		return off - on
	}
	return (bOn-aOn+day)%day < length(aOn, minuteOfDay(a.Off)) ||
		(aOn-bOn+day)%day < length(bOn, minuteOfDay(b.Off))
}

// minuteOfDay converts a validated "HH:MM" to minutes after midnight.
func minuteOfDay(s string) int {
	return (int(s[0]-'0')*10+int(s[1]-'0'))*60 + int(s[3]-'0')*10 + int(s[4]-'0')
}

func validHHMM(s string) bool {
	if len(s) != 5 || s[2] != ':' {
		return false
	}
	h := (int(s[0]-'0'))*10 + int(s[1]-'0')
	m := (int(s[3]-'0'))*10 + int(s[4]-'0')
	if s[0] < '0' || s[0] > '9' || s[1] < '0' || s[1] > '9' || s[3] < '0' || s[3] > '9' || s[4] < '0' || s[4] > '9' {
		return false
	}
	return h >= 0 && h <= 23 && m >= 0 && m <= 59
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Store defines access to application configuration.
type Store interface {
	Load() (*AppConfig, error)
	Save(cfg *AppConfig) error
	SetActiveAccount(accountID string) error
	GetActiveAccount() (string, error)
	SetCloseToTray(enabled bool) error
	GetCloseToTray() (bool, error)
	SetSmartRAMSaver(enabled bool) error
	GetSmartRAMSaver() (bool, error)
	SetDiskGuard(enabled bool) error
	GetDiskGuard() (bool, error)
	SetHTTPPort(port int) error
	GetHTTPPort() (int, error)
	SetRESTAPIEnabled(enabled bool) error
	GetRESTAPIEnabled() (bool, error)
	SetAutoStartAtLogin(enabled bool) error
	GetAutoStartAtLogin() (bool, error)
	SetWindowState(state WindowState) error
	GetWindowState() (*WindowState, error)
	SetAutoUpdate(enabled bool) error
	GetAutoUpdate() (bool, error)
	SetUpdateChannel(channel string) error
	GetUpdateChannel() (string, error)
	GetPrivacyBlurSettings() (*PrivacyBlurConfig, error)
	SetPrivacyBlurSettings(cfg PrivacyBlurConfig) error
	MergePrivacyBlurSettings(patch map[string]any) (*PrivacyBlurConfig, error)
}

// JSONStore is a thread-safe, atomic file-backed configuration store.
type JSONStore struct {
	path string
	mu   sync.RWMutex
}

// NewStore returns a Store reading and writing to the specified JSON path.
func NewStore(path string) Store {
	return &JSONStore{path: path}
}

// Load reads and parses the configuration file. If the file does not exist,
// an empty AppConfig is returned without error.
func (s *JSONStore) Load() (*AppConfig, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.loadLocked()
}

func (s *JSONStore) loadLocked() (*AppConfig, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return &AppConfig{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("config: read error: %w", err)
	}

	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))

	var cfg AppConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCorruptConfig, err)
	}
	return &cfg, nil
}

// Save atomically writes the configuration to disk.
func (s *JSONStore) Save(cfg *AppConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked(cfg)
}

func (s *JSONStore) saveLocked(cfg *AppConfig) error {
	if cfg == nil {
		cfg = &AppConfig{}
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("config: marshal error: %w", err)
	}

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("config: mkdir error: %w", err)
	}

	var rb [8]byte
	_, _ = rand.Read(rb[:])
	tmpPath := fmt.Sprintf("%s.tmp.%s", s.path, hex.EncodeToString(rb[:]))

	f, err := os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("config: tempfile open error: %w", err)
	}

	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("config: write error: %w", err)
	}

	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("config: sync error: %w", err)
	}

	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("config: close error: %w", err)
	}

	if err := os.Rename(tmpPath, s.path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("config: rename error: %w", err)
	}
	return nil
}

// update applies fn to the current configuration and persists the result
// atomically while holding the store's write lock, so concurrent updates
// cannot silently overwrite each other.
func (s *JSONStore) update(fn func(*AppConfig)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, err := s.loadLocked()
	if err != nil {
		return err
	}
	fn(cfg)
	return s.saveLocked(cfg)
}

// SetActiveAccount updates and persists the active account ID.
func (s *JSONStore) SetActiveAccount(accountID string) error {
	return s.update(func(cfg *AppConfig) { cfg.ActiveAccountID = accountID })
}

// GetActiveAccount loads and returns the active account ID.
func (s *JSONStore) GetActiveAccount() (string, error) {
	cfg, err := s.Load()
	if err != nil {
		return "", err
	}
	return cfg.ActiveAccountID, nil
}

// SetCloseToTray updates and persists the close-to-tray preference.
func (s *JSONStore) SetCloseToTray(enabled bool) error {
	return s.update(func(cfg *AppConfig) { cfg.CloseToTray = enabled })
}

// GetCloseToTray loads and returns the close-to-tray preference.
func (s *JSONStore) GetCloseToTray() (bool, error) {
	cfg, err := s.Load()
	if err != nil {
		return false, err
	}
	return cfg.CloseToTray, nil
}

// SetSmartRAMSaver updates and persists the smart RAM saver preference.
func (s *JSONStore) SetSmartRAMSaver(enabled bool) error {
	return s.update(func(cfg *AppConfig) { cfg.SmartRAMSaver = &enabled })
}

// GetSmartRAMSaver loads and returns the smart RAM saver preference.
// Defaults to true when unset.
func (s *JSONStore) GetSmartRAMSaver() (bool, error) {
	cfg, err := s.Load()
	if err != nil {
		return true, err
	}
	if cfg.SmartRAMSaver == nil {
		return true, nil
	}
	return *cfg.SmartRAMSaver, nil
}

// SetDiskGuard updates and persists the disk guard preference.
func (s *JSONStore) SetDiskGuard(enabled bool) error {
	return s.update(func(cfg *AppConfig) { cfg.DiskGuard = &enabled })
}

// GetDiskGuard loads and returns the disk guard preference.
// Defaults to false when unset.
func (s *JSONStore) GetDiskGuard() (bool, error) {
	cfg, err := s.Load()
	if err != nil {
		return false, err
	}
	if cfg.DiskGuard == nil {
		return false, nil
	}
	return *cfg.DiskGuard, nil
}

// SetHTTPPort updates and persists the localhost webhook port.
func (s *JSONStore) SetHTTPPort(port int) error {
	if !validHTTPPort(port) {
		return fmt.Errorf("config: invalid httpPort %d (want 1..65535)", port)
	}
	p := port
	return s.update(func(cfg *AppConfig) { cfg.HTTPPort = &p })
}

// GetHTTPPort loads and returns the localhost webhook port.
// Defaults to DefaultHTTPPort when unset or invalid on disk.
func (s *JSONStore) GetHTTPPort() (int, error) {
	cfg, err := s.Load()
	if err != nil {
		return DefaultHTTPPort, err
	}
	if cfg.HTTPPort == nil || !validHTTPPort(*cfg.HTTPPort) {
		return DefaultHTTPPort, nil
	}
	return *cfg.HTTPPort, nil
}

func validHTTPPort(port int) bool {
	return port >= 1 && port <= 65535
}

// SetRESTAPIEnabled updates and persists whether the localhost webhook runs.
func (s *JSONStore) SetRESTAPIEnabled(enabled bool) error {
	e := enabled
	return s.update(func(cfg *AppConfig) { cfg.RESTAPIEnabled = &e })
}

// GetRESTAPIEnabled loads the webhook switch. Defaults to false (opt-in).
func (s *JSONStore) GetRESTAPIEnabled() (bool, error) {
	cfg, err := s.Load()
	if err != nil {
		return false, err
	}
	if cfg.RESTAPIEnabled == nil {
		return false, nil
	}
	return *cfg.RESTAPIEnabled, nil
}

// SetAutoStartAtLogin updates and persists the start-at-login preference.
func (s *JSONStore) SetAutoStartAtLogin(enabled bool) error {
	return s.update(func(cfg *AppConfig) { cfg.AutoStartAtLogin = enabled })
}

// GetAutoStartAtLogin loads and returns the start-at-login preference.
func (s *JSONStore) GetAutoStartAtLogin() (bool, error) {
	cfg, err := s.Load()
	if err != nil {
		return false, err
	}
	return cfg.AutoStartAtLogin, nil
}

// UpdateChannels are the update channels the app understands.
const (
	UpdateChannelStable  = "stable"
	UpdateChannelNightly = "nightly"
)

// IsUpdateChannel reports whether ch is a known update channel.
func IsUpdateChannel(ch string) bool {
	return ch == UpdateChannelStable || ch == UpdateChannelNightly
}

// SetAutoUpdate updates and persists the auto-update preference. It is off by default.
func (s *JSONStore) SetAutoUpdate(enabled bool) error {
	return s.update(func(cfg *AppConfig) { cfg.AutoUpdate = enabled })
}

// GetAutoUpdate loads and returns the auto-update preference.
func (s *JSONStore) GetAutoUpdate() (bool, error) {
	cfg, err := s.Load()
	if err != nil {
		return false, err
	}
	return cfg.AutoUpdate, nil
}

// SetUpdateChannel updates and persists the update channel. Only "stable" and
// "nightly" are accepted; anything else returns an error and persists nothing.
func (s *JSONStore) SetUpdateChannel(channel string) error {
	if !IsUpdateChannel(channel) {
		return fmt.Errorf("config: unknown update channel %q (want stable or nightly)", channel)
	}
	return s.update(func(cfg *AppConfig) { cfg.UpdateChannel = channel })
}

// GetUpdateChannel loads and returns the update channel. A missing value
// defaults to "stable".
func (s *JSONStore) GetUpdateChannel() (string, error) {
	cfg, err := s.Load()
	if err != nil {
		return "", err
	}
	if cfg.UpdateChannel == "" {
		return UpdateChannelStable, nil
	}
	return cfg.UpdateChannel, nil
}

// SetWindowState persists the main window geometry.
func (s *JSONStore) SetWindowState(state WindowState) error {
	return s.update(func(cfg *AppConfig) { cfg.WindowState = &state })
}

// GetWindowState loads and returns the last persisted window geometry. It
// returns (nil, nil) when no state has been saved yet.
func (s *JSONStore) GetWindowState() (*WindowState, error) {
	cfg, err := s.Load()
	if err != nil {
		return nil, err
	}
	return cfg.WindowState, nil
}

// GetPrivacyBlurSettings loads the privacy blur section. It returns
// (nil, nil) when the section has never been written.
func (s *JSONStore) GetPrivacyBlurSettings() (*PrivacyBlurConfig, error) {
	cfg, err := s.Load()
	if err != nil {
		return nil, err
	}
	return cfg.PrivacyBlur, nil
}

// SetPrivacyBlurSettings normalizes cfg and replaces the whole section
// atomically.
func (s *JSONStore) SetPrivacyBlurSettings(cfg PrivacyBlurConfig) error {
	return s.update(func(c *AppConfig) {
		normalized := NormalizePrivacyBlurConfig(cfg)
		c.PrivacyBlur = &normalized
	})
}

// MergePrivacyBlurSettings applies the recognized keys of patch to the stored
// section (or to the defaults when unwritten) under the store's write lock,
// and returns the merged, normalized result. Unrecognized keys and values of
// the wrong type are ignored; out-of-range numbers are clamped. Concurrent
// callers serialize on the lock instead of clobbering each other.
func (s *JSONStore) MergePrivacyBlurSettings(patch map[string]any) (*PrivacyBlurConfig, error) {
	if err := s.update(func(c *AppConfig) {
		base := DefaultPrivacyBlurConfig()
		if c.PrivacyBlur != nil {
			base = *c.PrivacyBlur
		}
		merged := applyPrivacyBlurPatch(base, patch)
		c.PrivacyBlur = &merged
	}); err != nil {
		return nil, err
	}
	return s.GetPrivacyBlurSettings()
}

// applyPrivacyBlurPatch applies recognized keys of patch to base and returns
// the normalized result. patch values of the wrong type are ignored.
func applyPrivacyBlurPatch(base PrivacyBlurConfig, patch map[string]any) PrivacyBlurConfig {
	for key, value := range patch {
		switch key {
		case "enabled":
			if v, ok := value.(bool); ok {
				base.Enabled = v
			}
		case "privacyMode":
			if v, ok := value.(string); ok {
				base.PrivacyMode = v
			}
		case "blurAmount":
			if v, ok := asIntPatch(value); ok {
				base.BlurAmount = v
			}
		case "animation":
			if v, ok := value.(bool); ok {
				base.Animation = v
			}
		case "animationDuration":
			if v, ok := value.(float64); ok {
				base.AnimationDuration = v
			}
		case "inputOpacity":
			if v, ok := asIntPatch(value); ok {
				base.InputOpacity = v
			}
		case "unblurLastN":
			if v, ok := value.(bool); ok {
				base.UnblurLastN = v
			}
		case "unblurLastNCount":
			if v, ok := asIntPatch(value); ok {
				base.UnblurLastNCount = v
			}
		case "blurAvatars":
			if v, ok := value.(bool); ok {
				base.BlurAvatars = v
			}
		case "blurNames":
			if v, ok := value.(bool); ok {
				base.BlurNames = v
			}
		case "blurPreviews":
			if v, ok := value.(bool); ok {
				base.BlurPreviews = v
			}
		case "blurTextChats":
			if v, ok := value.(bool); ok {
				base.BlurTextChats = v
			}
		case "blurStickers":
			if v, ok := value.(bool); ok {
				base.BlurStickers = v
			}
		case "blurMediaPreview":
			if v, ok := value.(bool); ok {
				base.BlurMediaPreview = v
			}
		case "blurMediaGallery":
			if v, ok := value.(bool); ok {
				base.BlurMediaGallery = v
			}
		case "blurInput":
			if v, ok := value.(bool); ok {
				base.BlurInput = v
			}
		}
	}
	return NormalizePrivacyBlurConfig(base)
}

// asIntPatch accepts the numeric types a JSON decoder produces (float64) and
// int/int64 for hand-built patches, truncating toward zero.
func asIntPatch(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		return int(n), true
	case float32:
		return int(n), true
	case int:
		return n, true
	case int64:
		return int(n), true
	default:
		return 0, false
	}
}
