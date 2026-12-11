//go:build !windows

package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInstallExecutableUnix(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "rsk")
	temp := filepath.Join(dir, ".rsk.new")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(temp, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	backup, scheduled, _, err := installExecutable(temp, target, "99.0.1", os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if scheduled {
		t.Fatal("unix replacement should be immediate")
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new" {
		t.Fatalf("target = %q", got)
	}
	old, err := os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}
	if string(old) != "old" {
		t.Fatalf("backup = %q", old)
	}
}

func TestUpgradeEndToEndUnix(t *testing.T) {
	private := useTestSigningKey(t)
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	payload, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(payload)
	assetName := AssetName(runtime.GOOS, runtime.GOARCH)
	sumsData := []byte(fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), assetName))
	signature := base64.StdEncoding.EncodeToString(ed25519.Sign(private, sumsData))

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/" + Repository + "/releases/latest":
			fmt.Fprintf(w, `{
				"tag_name":"v99.0.2",
				"html_url":%q,
				"assets":[
					{"name":%q,"size":%d,"browser_download_url":%q},
					{"name":"SHA256SUMS.txt","size":%d,"browser_download_url":%q},
					{"name":"SHA256SUMS.txt.sig","size":%d,"browser_download_url":%q}
				]
			}`, server.URL+"/release", assetName, len(payload), server.URL+"/client",
				len(sumsData), server.URL+"/sums", len(signature), server.URL+"/sig")
		case "/client":
			_, _ = w.Write(payload)
		case "/sums":
			_, _ = w.Write(sumsData)
		case "/sig":
			_, _ = w.Write([]byte(signature))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	oldBase := apiBaseURL
	apiBaseURL = server.URL
	defer func() { apiBaseURL = oldBase }()
	dir := t.TempDir()
	target := filepath.Join(dir, "rsk")
	if err := copyFile(binary, target); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RSK_HOME", dir)
	t.Setenv("RSK_UPDATE_TEST_HELPER", "1")
	t.Setenv("RSK_UPDATE_TEST_VERSION", "99.0.2")

	result, err := upgradeWithDependencies(context.Background(), UpgradeOptions{}, upgradeDependencies{
		executable: func() (string, error) { return target, nil },
		install:    installExecutable,
		parentPID:  os.Getpid(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Installed || result.Latest != "99.0.2" {
		t.Fatalf("unexpected upgrade result: %+v", result)
	}
	out, err := exec.Command(target, "version").CombinedOutput()
	if err != nil {
		t.Fatalf("run upgraded client: %v (%s)", err, out)
	}
	if !strings.Contains(string(out), "rsk 99.0.2 (api 1)") {
		t.Fatalf("upgraded client output = %q", out)
	}
}
