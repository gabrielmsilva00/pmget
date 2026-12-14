package upgrade

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const Repo = "gabrielmsilva00/pmget"

// Release holds minimal metadata returned by the GitHub Releases API.
type Release struct {
	TagName string  `json:"tag_name"`
	Assets  []Asset `json:"assets"`
}

// Asset represents a single downloadable release asset.
type Asset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// FetchLatestRelease queries GitHub for the latest published release.
func FetchLatestRelease(ctx context.Context) (Release, error) {
	url := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", Repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "pmget-updater")

	client := &http.Client{Timeout: 4 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("GitHub API returned status %d", resp.StatusCode)
	}
	var rel Release
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return Release{}, err
	}
	return rel, nil
}

// FetchLatestVersion returns the latest version string without leading "v".
func FetchLatestVersion(ctx context.Context) (string, error) {
	rel, err := FetchLatestRelease(ctx)
	if err != nil {
		return "", err
	}
	return strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v"), nil
}

// CompareVersions compares two semver strings (major.minor.patch).
// Returns -1 if a < b, 0 if a == b, 1 if a > b.
func CompareVersions(a, b string) int {
	pa := parseSemver(a)
	pb := parseSemver(b)
	for i := 0; i < 3; i++ {
		if pa[i] < pb[i] {
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
	}
	return 0
}

func parseSemver(v string) [3]int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	var out [3]int
	for i := 0; i < 3 && i < len(parts); i++ {
		out[i], _ = strconv.Atoi(parts[i])
	}
	return out
}

// ExpectedAssetName returns the archive filename for the given version/OS/arch.
func ExpectedAssetName(version, goos, goarch string) string {
	ver := strings.TrimPrefix(version, "v")
	ext := "tar.gz"
	if goos == "windows" {
		ext = "zip"
	}
	return fmt.Sprintf("pmget_%s_%s_%s.%s", ver, goos, goarch, ext)
}

// SelfUpgrade downloads the latest GitHub Release archive for the current OS/arch,
// verifies its SHA-256 checksum, extracts the binary, and atomically replaces the current executable.
func SelfUpgrade(ctx context.Context, currentVersion string, out io.Writer) error {
	fmt.Fprintf(out, "Checking for updates (current: v%s)...\n", currentVersion)
	rel, err := FetchLatestRelease(ctx)
	if err != nil {
		return fmt.Errorf("failed to check latest release: %w", err)
	}
	latest := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	if latest == "" {
		return fmt.Errorf("latest release has no version tag")
	}
	if CompareVersions(currentVersion, latest) >= 0 {
		fmt.Fprintf(out, "Already on the latest version (v%s).\n", currentVersion)
		return nil
	}

	targetOS := runtime.GOOS
	if targetOS == "linux" && (os.Getenv("TERMUX_VERSION") != "" || strings.Contains(os.Getenv("PREFIX"), "com.termux")) && runtime.GOARCH == "arm64" {
		targetOS = "android"
	}
	candidates := []string{ExpectedAssetName(latest, targetOS, runtime.GOARCH)}
	if targetOS == "android" {
		candidates = append(candidates, ExpectedAssetName(latest, "linux", runtime.GOARCH))
	}

	var assetName, assetURL, checksumURL string
	for _, a := range rel.Assets {
		if a.Name == "checksums.txt" {
			checksumURL = a.BrowserDownloadURL
		}
	}
	for _, cand := range candidates {
		for _, a := range rel.Assets {
			if a.Name == cand {
				assetName = a.Name
				assetURL = a.BrowserDownloadURL
				break
			}
		}
		if assetURL != "" {
			break
		}
	}
	if assetURL == "" {
		return fmt.Errorf("release v%s does not provide asset %s", latest, candidates[0])
	}

	fmt.Fprintf(out, "Downloading pmget v%s (%s)...\n", latest, assetName)
	archiveBytes, err := downloadBytes(ctx, assetURL)
	if err != nil {
		return fmt.Errorf("download failed: %w", err)
	}

	if checksumURL != "" {
		csBytes, err := downloadBytes(ctx, checksumURL)
		if err != nil {
			return fmt.Errorf("failed to download checksums.txt: %w", err)
		}
		if err := VerifyChecksum(archiveBytes, assetName, string(csBytes)); err != nil {
			return err
		}
		fmt.Fprintln(out, "Checksum verified (SHA-256).")
	}

	binName := "pmget"
	if runtime.GOOS == "windows" {
		binName = "pmget.exe"
	}
	var binBytes []byte
	if strings.HasSuffix(assetName, ".zip") {
		binBytes, err = extractFromZip(archiveBytes, binName)
	} else {
		binBytes, err = extractFromTarGz(archiveBytes, binName)
	}
	if err != nil {
		return fmt.Errorf("failed to extract %s: %w", binName, err)
	}

	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("cannot locate current executable: %w", err)
	}
	exePath, _ = filepath.EvalSymlinks(exePath)

	dir := filepath.Dir(exePath)
	tmp, err := os.CreateTemp(dir, ".pmget-upgrade-*")
	if err != nil {
		return fmt.Errorf("cannot write to %s (try reinstalling with sudo): %w", dir, err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(binBytes); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, exePath); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("failed to replace %s: %w", exePath, err)
	}
	fmt.Fprintf(out, "Upgraded pmget v%s -> v%s (%s)\n", currentVersion, latest, exePath)
	return nil
}

// VerifyChecksum checks data's SHA-256 digest against the matching line in checksumsTxt.
func VerifyChecksum(data []byte, filename, checksumsTxt string) error {
	sum := sha256.Sum256(data)
	actual := hex.EncodeToString(sum[:])
	for _, line := range strings.Split(checksumsTxt, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.TrimPrefix(fields[1], "*") == filename {
			if strings.EqualFold(fields[0], actual) {
				return nil
			}
			return fmt.Errorf("checksum mismatch for %s: expected %s, got %s", filename, fields[0], actual)
		}
	}
	return fmt.Errorf("checksum entry for %s not found in checksums.txt", filename)
}

func downloadBytes(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "pmget-updater")
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, url)
	}
	return io.ReadAll(resp.Body)
}

func extractFromTarGz(data []byte, target string) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if filepath.Base(hdr.Name) == target && hdr.Typeflag == tar.TypeReg {
			return io.ReadAll(tr)
		}
	}
	return nil, fmt.Errorf("%s not found in tar.gz archive", target)
}

func extractFromZip(data []byte, target string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if filepath.Base(f.Name) == target {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(rc)
		}
	}
	return nil, fmt.Errorf("%s not found in zip archive", target)
}
