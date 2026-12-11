package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"remote-skill/internal/version"
)

const maxClientAssetSize = 128 << 20

// UpgradeOptions controls an explicit client upgrade.
type UpgradeOptions struct {
	Force  bool
	DryRun bool
}

// UpgradeResult describes the selected release or completed install.
type UpgradeResult struct {
	Current    string `json:"current"`
	Latest     string `json:"latest"`
	UpToDate   bool   `json:"up_to_date"`
	Asset      string `json:"asset"`
	AssetURL   string `json:"asset_url"`
	ReleaseURL string `json:"release_url"`
	SHA256     string `json:"sha256"`
	Target     string `json:"target,omitempty"`
	Backup     string `json:"backup,omitempty"`
	Installed  bool   `json:"installed"`
	Scheduled  bool   `json:"scheduled"`
	DryRun     bool   `json:"dry_run"`
	HelperLog  string `json:"helper_log,omitempty"`
}

type upgradeDependencies struct {
	executable func() (string, error)
	install    func(temp, target, version string, parentPID int) (backup string, scheduled bool, logPath string, err error)
	parentPID  int
}

// Upgrade releases the current client to the latest stable GitHub release.
func Upgrade(ctx context.Context, opts UpgradeOptions) (*UpgradeResult, error) {
	return upgradeWithDependencies(ctx, opts, upgradeDependencies{
		executable: os.Executable,
		install:    installExecutable,
		parentPID:  os.Getpid(),
	})
}

func upgradeWithDependencies(ctx context.Context, opts UpgradeOptions, deps upgradeDependencies) (*UpgradeResult, error) {
	release, err := Latest(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	cache := LoadCache()
	cache.CheckedAt = now
	cache.Latest = NormalizeVersion(release.TagName)
	cache.ReleaseURL = release.HTMLURL
	cache.LastError = ""
	_ = SaveCache(cache)

	result := &UpgradeResult{
		Current:    NormalizeVersion(version.Version),
		Latest:     NormalizeVersion(release.TagName),
		ReleaseURL: release.HTMLURL,
		DryRun:     opts.DryRun,
	}
	newer := IsNewer(result.Current, result.Latest)
	same := result.Current == result.Latest
	if !newer && !(opts.Force && same) {
		result.UpToDate = true
		return result, nil
	}
	asset, err := release.AssetFor(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return nil, err
	}
	sums, err := release.ChecksumAsset()
	if err != nil {
		return nil, err
	}
	signature, err := release.SignatureAsset()
	if err != nil {
		return nil, err
	}
	result.Asset = asset.Name
	result.AssetURL = asset.BrowserDownloadURL
	sumsData, err := fetchBytes(ctx, &http.Client{Timeout: 30 * time.Second}, sums.BrowserDownloadURL, 1<<20)
	if err != nil {
		return nil, err
	}
	if err := verifyChecksumSignature(ctx, signature.BrowserDownloadURL, sumsData); err != nil {
		return nil, err
	}
	expected, err := checksumFor(sumsData, asset.Name)
	if err != nil {
		return nil, err
	}
	result.SHA256 = expected
	if opts.DryRun {
		return result, nil
	}

	target, err := deps.executable()
	if err != nil {
		return nil, fmt.Errorf("locate current rsk executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(target); err == nil {
		target = resolved
	}
	result.Target = target

	client := &http.Client{Timeout: 2 * time.Minute}
	temp, actual, err := downloadClient(ctx, client, asset, filepath.Dir(target))
	if err != nil {
		return nil, err
	}
	if actual != expected {
		_ = os.Remove(temp)
		return nil, fmt.Errorf("checksum mismatch for %s: got %s, want %s", asset.Name, actual, expected)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(temp, 0o755); err != nil {
			_ = os.Remove(temp)
			return nil, err
		}
	}
	if err := verifyClientVersion(ctx, temp, result.Latest); err != nil {
		_ = os.Remove(temp)
		return nil, err
	}

	backup, scheduled, logPath, err := deps.install(temp, target, result.Latest, deps.parentPID)
	if err != nil {
		_ = os.Remove(temp)
		return nil, err
	}
	result.Backup = backup
	result.Scheduled = scheduled
	result.Installed = !scheduled
	result.HelperLog = logPath
	return result, nil
}

func checksumFor(data []byte, assetName string) (string, error) {
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name == assetName {
			sum := strings.ToLower(fields[0])
			if len(sum) != sha256.Size*2 {
				return "", fmt.Errorf("invalid checksum for %s", assetName)
			}
			if _, err := hex.DecodeString(sum); err != nil {
				return "", fmt.Errorf("invalid checksum for %s: %w", assetName, err)
			}
			return sum, nil
		}
	}
	return "", fmt.Errorf("%s does not list %s", checksumAsset, assetName)
}

func fetchBytes(ctx context.Context, client *http.Client, url string, max int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "rsk/"+version.Version)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: HTTP %d", url, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("download %s exceeds %d bytes", url, max)
	}
	return data, nil
}

func downloadClient(ctx context.Context, client *http.Client, asset *Asset, dir string) (string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.BrowserDownloadURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", "rsk/"+version.Version)
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("download %s: HTTP %d", asset.Name, resp.StatusCode)
	}
	ext := filepath.Ext(asset.Name)
	pattern := ".rsk.new-*" + ext
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", "", fmt.Errorf("create upgrade temporary file: %w", err)
	}
	path := f.Name()
	ok := false
	defer func() {
		_ = f.Close()
		if !ok {
			_ = os.Remove(path)
		}
	}()
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, hash), io.LimitReader(resp.Body, maxClientAssetSize+1))
	if err != nil {
		return "", "", err
	}
	if n > maxClientAssetSize {
		return "", "", fmt.Errorf("client asset exceeds %d bytes", maxClientAssetSize)
	}
	if asset.Size > 0 && n != asset.Size {
		return "", "", fmt.Errorf("downloaded %d bytes, release metadata says %d", n, asset.Size)
	}
	if err := f.Sync(); err != nil {
		return "", "", err
	}
	if err := f.Close(); err != nil {
		return "", "", err
	}
	ok = true
	return path, hex.EncodeToString(hash.Sum(nil)), nil
}

func verifyClientVersion(ctx context.Context, binary, want string) error {
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(runCtx, binary, "version").CombinedOutput()
	if err != nil {
		return fmt.Errorf("verify downloaded client: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	needle := "rsk " + NormalizeVersion(want) + " (api "
	if !strings.Contains(string(out), needle) {
		return fmt.Errorf("downloaded client reported %q, want %s", strings.TrimSpace(string(out)), NormalizeVersion(want))
	}
	return nil
}
