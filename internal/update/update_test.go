package update

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"remote-skill/internal/version"
)

func useTestSigningKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	old := releasePublicKey
	releasePublicKey = public
	t.Cleanup(func() { releasePublicKey = old })
	return private
}

func TestMain(m *testing.M) {
	if os.Getenv("RSK_UPDATE_TEST_HELPER") == "1" {
		fmt.Printf("rsk %s (api 1)\n", os.Getenv("RSK_UPDATE_TEST_VERSION"))
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestIsNewer(t *testing.T) {
	cases := []struct {
		current string
		latest  string
		want    bool
	}{
		{"0.3.0", "v0.3.1", true},
		{"v0.3.1", "0.3.0", false},
		{"0.3.0", "v0.3.0", false},
		{"v0.4.0-rc.1", "v0.4.0", true},
		{"v0.4.0", "v0.4.0-rc.1", false},
		{"v0.4.0-rc.1", "v0.4.0-rc.2", true},
		{"v1.0.0+build.2", "v1.0.0+build.1", false},
	}
	for _, c := range cases {
		if got := IsNewer(c.current, c.latest); got != c.want {
			t.Errorf("IsNewer(%q, %q) = %v want %v", c.current, c.latest, got, c.want)
		}
	}
	if IsNewer("dev", "v0.4.0") {
		t.Error("invalid current versions must not be upgraded automatically")
	}
	if !IsOlder("v0.3.0", "v0.4.0") || IsOlder("v0.4.0", "v0.4.0") {
		t.Error("IsOlder did not follow semantic version ordering")
	}
}

func TestCacheRoundTripAndNotification(t *testing.T) {
	t.Setenv("RSK_HOME", t.TempDir())
	checked := time.Now().Add(-time.Hour).Round(time.Second)
	cache := Cache{
		CheckedAt:  checked,
		Latest:     "99.0.0",
		ReleaseURL: "https://example.test/release",
	}
	if err := SaveCache(cache); err != nil {
		t.Fatal(err)
	}
	got := LoadCache()
	if !got.CheckedAt.Equal(checked) || got.Latest != cache.Latest {
		t.Fatalf("cache round trip = %+v", got)
	}
	status := CachedStatus()
	if status == nil || !status.UpdateReady {
		t.Fatalf("expected cached update, got %+v", status)
	}
	if got := StartAutoCheck(); got == nil || !got.UpdateReady {
		t.Fatalf("expected StartAutoCheck to use the cached update, got %+v", got)
	}
	if !strings.Contains(status.Prompt(), "rsk upgrade") {
		t.Fatalf("prompt is missing upgrade command: %q", status.Prompt())
	}
	MarkNotified()
	if got := LoadCache(); got.NotifiedAt.IsZero() {
		t.Fatal("notification timestamp was not saved")
	}
	if got := StartAutoCheck(); got != nil {
		t.Fatalf("notification repeated too soon: %+v", got)
	}
}

func TestCheckLockAndFailureBackoff(t *testing.T) {
	t.Setenv("RSK_HOME", t.TempDir())
	token, ok := acquireCheckLock()
	if !ok || token == "" {
		t.Fatal("first lock acquisition failed")
	}
	if _, ok := acquireCheckLock(); ok {
		t.Fatal("second lock acquisition should be blocked")
	}
	releaseCheckLock(token)
	second, ok := acquireCheckLock()
	if !ok {
		t.Fatal("lock was not released")
	}
	releaseCheckLock(second)

	cache := Cache{FailureCount: 3}
	now := time.Now()
	recordCheckFailure(&cache, fmt.Errorf("offline"), now)
	if cache.FailureCount != 4 {
		t.Fatalf("failure count = %d", cache.FailureCount)
	}
	if cache.NextCheckAt.Sub(now) != 6*time.Hour {
		t.Fatalf("backoff = %s", cache.NextCheckAt.Sub(now))
	}
}

func TestFetchLatestSelectsRelease(t *testing.T) {
	assetName := AssetName(runtime.GOOS, runtime.GOARCH)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/"+Repository+"/releases/latest" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{
			"tag_name":"v9.1.2",
			"html_url":"https://example.test/release",
			"assets":[
				{"name":%q,"size":12,"browser_download_url":"https://example.test/client"},
				{"name":"SHA256SUMS.txt","size":80,"browser_download_url":"https://example.test/sums"}
			]
		}`, assetName)
	}))
	defer server.Close()

	release, err := FetchLatest(context.Background(), server.Client(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if release.TagName != "v9.1.2" {
		t.Fatalf("tag = %q", release.TagName)
	}
	asset, err := release.AssetFor(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	if asset.Name != assetName {
		t.Fatalf("asset = %q want %q", asset.Name, assetName)
	}
}

func TestWindowsARM64AssetName(t *testing.T) {
	if got := AssetName("windows", "arm64"); got != "rsk_windows_arm64.exe" {
		t.Fatalf("windows arm64 asset = %q", got)
	}
}

func TestUpgradeDryRun(t *testing.T) {
	private := useTestSigningKey(t)
	assetName := AssetName(runtime.GOOS, runtime.GOARCH)
	payload := []byte("new client")
	sum := sha256.Sum256(payload)
	sumsData := []byte(fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), assetName))
	signature := base64.StdEncoding.EncodeToString(ed25519.Sign(private, sumsData))
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/" + Repository + "/releases/latest":
			fmt.Fprintf(w, `{
				"tag_name":"v99.0.1",
				"html_url":%q,
				"assets":[
					{"name":%q,"size":%d,"browser_download_url":%q},
					{"name":"SHA256SUMS.txt","size":%d,"browser_download_url":%q},
					{"name":"SHA256SUMS.txt.sig","size":%d,"browser_download_url":%q}
				]
			}`, server.URL+"/release", assetName, len(payload), server.URL+"/client",
				len(sumsData), server.URL+"/sums", len(signature), server.URL+"/sig")
		case "/sums":
			_, _ = w.Write(sumsData)
		case "/sig":
			_, _ = w.Write([]byte(signature))
		case "/client":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	oldBase := apiBaseURL
	apiBaseURL = server.URL
	defer func() { apiBaseURL = oldBase }()
	t.Setenv("RSK_HOME", t.TempDir())

	result, err := Upgrade(context.Background(), UpgradeOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.UpToDate || result.Latest != "99.0.1" || result.Asset != assetName {
		t.Fatalf("unexpected upgrade result: %+v", result)
	}
	if result.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("checksum = %q", result.SHA256)
	}
	if version.Version == result.Latest {
		t.Fatal("test release must differ from current version")
	}
}

func TestForceDoesNotDowngrade(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"tag_name":"v0.0.1","html_url":"https://example.test/old","assets":[]}`)
	}))
	defer server.Close()

	oldBase := apiBaseURL
	apiBaseURL = server.URL
	defer func() { apiBaseURL = oldBase }()
	t.Setenv("RSK_HOME", t.TempDir())

	result, err := Upgrade(context.Background(), UpgradeOptions{Force: true, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if !result.UpToDate {
		t.Fatalf("force must not downgrade an older release: %+v", result)
	}
}

func TestDownloadClientVerifiesSizeAndHash(t *testing.T) {
	payload := []byte("verified client payload")
	sum := sha256.Sum256(payload)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	asset := &Asset{
		Name:               "rsk_test",
		Size:               int64(len(payload)),
		BrowserDownloadURL: server.URL,
	}
	path, got, err := downloadClient(context.Background(), server.Client(), asset, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	if got != hex.EncodeToString(sum[:]) {
		t.Fatalf("hash = %q", got)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(payload) {
		t.Fatalf("download = %q", data)
	}
}

func TestChecksumSignatureRejectsWrongKey(t *testing.T) {
	_ = useTestSigningKey(t)
	_, otherPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sums := []byte("checksums")
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(otherPrivate, sums))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(sig))
	}))
	defer server.Close()
	if err := verifyChecksumSignature(context.Background(), server.URL, sums); err == nil {
		t.Fatal("signature from the wrong key was accepted")
	}
}

func TestEmbeddedReleaseKeyFixture(t *testing.T) {
	data := []byte("fixture  rsk_test\n")
	signature, err := base64.StdEncoding.DecodeString("rsFIg6pET4K2sa0Ufvr03itg4j6HXrDk5dqRPfQpeyjuTj4rz+SPV8yvQPYQxbTfO3fMd1EH0GrQnrj5NZ7eBg==")
	if err != nil {
		t.Fatal(err)
	}
	if !ed25519.Verify(mustPublicKey(releasePublicKeyBase64), data, signature) {
		t.Fatal("embedded release key does not match the release signing fixture")
	}
}

func TestCommittedPublicKeyMatchesClient(t *testing.T) {
	path := filepath.Join("..", "..", "tools", "releasesign", "release-public-key.pub")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(data)) != releasePublicKeyBase64 {
		t.Fatal("committed release public key does not match the embedded client key")
	}
}
