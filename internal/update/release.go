package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"remote-skill/internal/version"
)

const (
	Repository    = "LiaoZiqi-GZFLS/remote-skill"
	CheckInterval = 24 * time.Hour
	checksumAsset = "SHA256SUMS.txt"
)

var apiBaseURL = "https://api.github.com"

// Asset is one GitHub Release download.
type Asset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// Release is the subset of the GitHub Release API used by rsk.
type Release struct {
	TagName    string  `json:"tag_name"`
	HTMLURL    string  `json:"html_url"`
	Assets     []Asset `json:"assets"`
	Draft      bool    `json:"draft"`
	Prerelease bool    `json:"prerelease"`
}

// Status describes an available update.
type Status struct {
	Current     string    `json:"current"`
	Latest      string    `json:"latest"`
	ReleaseURL  string    `json:"release_url,omitempty"`
	CheckedAt   time.Time `json:"checked_at"`
	UpdateReady bool      `json:"update_available"`
}

// Cache is the result of the most recent background check.
type Cache struct {
	CheckedAt    time.Time `json:"checked_at"`
	NotifiedAt   time.Time `json:"notified_at,omitempty"`
	NextCheckAt  time.Time `json:"next_check_at,omitempty"`
	Latest       string    `json:"latest,omitempty"`
	ReleaseURL   string    `json:"release_url,omitempty"`
	LastError    string    `json:"last_error,omitempty"`
	FailureCount int       `json:"failure_count,omitempty"`
	AttemptCount int       `json:"attempt_count,omitempty"`
}

func defaultHTTPClient() *http.Client {
	return &http.Client{Timeout: 20 * time.Second}
}

// FetchLatest reads the newest stable release from the GitHub API.
func FetchLatest(ctx context.Context, client *http.Client, baseURL string) (*Release, error) {
	if client == nil {
		client = defaultHTTPClient()
	}
	url := strings.TrimRight(baseURL, "/") + "/repos/" + Repository + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "rsk/"+version.Version)
	if token := os.Getenv("RSK_GITHUB_TOKEN"); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return nil, fmt.Errorf("GitHub release check: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var release Release
	dec := json.NewDecoder(io.LimitReader(resp.Body, 2<<20))
	if err := dec.Decode(&release); err != nil {
		return nil, fmt.Errorf("decode GitHub release: %w", err)
	}
	if release.Draft || release.Prerelease {
		return nil, fmt.Errorf("latest GitHub release is not stable")
	}
	if _, err := parseVersion(release.TagName); err != nil {
		return nil, err
	}
	return &release, nil
}

// Latest performs a check against the public GitHub API.
func Latest(ctx context.Context) (*Release, error) {
	return FetchLatest(ctx, defaultHTTPClient(), apiBaseURL)
}

// CheckNow performs a foreground release check and refreshes the cache.
func CheckNow(ctx context.Context) (*Status, error) {
	release, err := Latest(ctx)
	if err != nil {
		cache := LoadCache()
		cache.CheckedAt = time.Now()
		recordCheckFailure(&cache, err, cache.CheckedAt)
		_ = SaveCache(cache)
		return nil, err
	}
	now := time.Now()
	cache := LoadCache()
	latest := NormalizeVersion(release.TagName)
	if cache.Latest != latest {
		cache.NotifiedAt = time.Time{}
	}
	cache.CheckedAt = now
	cache.Latest = latest
	cache.ReleaseURL = release.HTMLURL
	cache.LastError = ""
	cache.NextCheckAt = time.Time{}
	cache.FailureCount = 0
	_ = SaveCache(cache)
	return StatusFor(release, now), nil
}

func recordCheckFailure(cache *Cache, err error, now time.Time) {
	cache.LastError = err.Error()
	cache.FailureCount++
	backoff := time.Hour
	for i := 1; i < cache.FailureCount && backoff < 6*time.Hour; i++ {
		backoff *= 2
	}
	if backoff > 6*time.Hour {
		backoff = 6 * time.Hour
	}
	cache.NextCheckAt = now.Add(backoff)
}

// AssetName is the release asset expected for a client platform.
func AssetName(goos, goarch string) string {
	name := "rsk_" + goos + "_" + goarch
	if goos == "windows" {
		name += ".exe"
	}
	return name
}

// AssetFor selects the current platform's client asset.
func (r *Release) AssetFor(goos, goarch string) (*Asset, error) {
	want := AssetName(goos, goarch)
	for i := range r.Assets {
		if r.Assets[i].Name == want {
			return &r.Assets[i], nil
		}
	}
	return nil, fmt.Errorf("release %s has no asset %s", r.TagName, want)
}

// ChecksumAsset returns SHA256SUMS.txt.
func (r *Release) ChecksumAsset() (*Asset, error) {
	for i := range r.Assets {
		if r.Assets[i].Name == checksumAsset {
			return &r.Assets[i], nil
		}
	}
	return nil, fmt.Errorf("release %s has no %s", r.TagName, checksumAsset)
}

// StatusFor builds an update status for the running client.
func StatusFor(release *Release, checkedAt time.Time) *Status {
	if release == nil {
		return nil
	}
	status := &Status{
		Current:    version.Version,
		Latest:     NormalizeVersion(release.TagName),
		ReleaseURL: release.HTMLURL,
		CheckedAt:  checkedAt,
	}
	status.UpdateReady = IsNewer(status.Current, status.Latest)
	return status
}

// Prompt is the one-line update notice written to stderr.
func (s *Status) Prompt() string {
	if s == nil || !s.UpdateReady {
		return ""
	}
	text := fmt.Sprintf("rsk: update available v%s -> v%s; run `rsk upgrade`", NormalizeVersion(s.Current), s.Latest)
	if s.ReleaseURL != "" {
		text += " (" + s.ReleaseURL + ")"
	}
	return text
}

// CachePath is the per-user update-check state file.
func CachePath() string {
	if root := os.Getenv("RSK_HOME"); root != "" {
		return filepath.Join(root, "update.json")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".rsk", "update.json")
}

// LoadCache reads cached update state, returning an empty cache when absent.
func LoadCache() Cache {
	path := CachePath()
	if path == "" {
		return Cache{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Cache{}
	}
	var cache Cache
	if json.Unmarshal(data, &cache) != nil {
		return Cache{}
	}
	return cache
}

// SaveCache writes update state atomically with user-only permissions.
func SaveCache(cache Cache) error {
	path := CachePath()
	if path == "" {
		return fmt.Errorf("cannot determine update cache path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".update-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		_ = f.Close()
		if !ok {
			_ = os.Remove(tmp)
		}
	}()
	if err := f.Chmod(0o600); err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	ok = true
	return nil
}

// CachedStatus returns a cached newer release, if one is known.
func CachedStatus() *Status {
	cache := LoadCache()
	return cachedStatus(cache)
}

func cachedStatus(cache Cache) *Status {
	if cache.Latest == "" {
		return nil
	}
	status := &Status{
		Current:    version.Version,
		Latest:     NormalizeVersion(cache.Latest),
		ReleaseURL: cache.ReleaseURL,
		CheckedAt:  cache.CheckedAt,
	}
	status.UpdateReady = IsNewer(status.Current, status.Latest)
	if !status.UpdateReady {
		return nil
	}
	return status
}

// MarkNotified records that the current update was shown to the user.
func MarkNotified() {
	cache := LoadCache()
	cache.NotifiedAt = time.Now()
	_ = SaveCache(cache)
}
