package upgrade

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	if CompareVersions("1.0.1", "2.0.0") != -1 {
		t.Fatal("expected 1.0.1 < 2.0.0")
	}
	if CompareVersions("v2.0.0", "2.0.0") != 0 {
		t.Fatal("expected v2.0.0 == 2.0.0")
	}
	if CompareVersions("2.1.0", "2.0.9") != 1 {
		t.Fatal("expected 2.1.0 > 2.0.9")
	}
}

func TestVerifyChecksum(t *testing.T) {
	data := []byte("pmget-binary-payload")
	sum := sha256.Sum256(data)
	hexSum := hex.EncodeToString(sum[:])
	txt := hexSum + "  pmget_2.0.0_linux_amd64.tar.gz\n"

	if err := VerifyChecksum(data, "pmget_2.0.0_linux_amd64.tar.gz", txt); err != nil {
		t.Fatalf("valid checksum failed: %v", err)
	}
	if err := VerifyChecksum([]byte("tampered"), "pmget_2.0.0_linux_amd64.tar.gz", txt); err == nil {
		t.Fatal("expected mismatch error")
	}
	if err := VerifyChecksum(data, "missing.tar.gz", txt); err == nil {
		t.Fatal("expected missing entry error")
	}
}
