package services

import (
	"strings"
	"testing"
)

func TestNewSigning(t *testing.T) {
	s, err := NewSigning("gcpkms://projects/p/locations/global/keyRings/r/cryptoKeys/images", false, "", "", true)
	if err != nil || s.Key == "" || s.Keyless != nil {
		t.Errorf("key: %+v, %v", s, err)
	}
	// A signed image carries its SBOM unless sbom is false.
	if !s.AttestsSBOM() || (*Signing)(nil).AttestsSBOM() {
		t.Error("the SBOM is on by default, and off unsigned")
	}
	if s, err := NewSigning("k", false, "", "", false); err != nil || s.AttestsSBOM() {
		t.Errorf("sbom false: %+v, %v", s, err)
	}

	// Keyless alone: GitHub's issuer and any workflow; the repository is
	// checked when verifying.
	s, err = NewSigning("", true, "", "", true)
	if err != nil || s.Keyless == nil || s.Keyless.Identity != AnyGitHubWorkflow || s.Keyless.Issuer != GitHubIssuer {
		t.Errorf("keyless: %+v, %v", s, err)
	}
	s, err = NewSigning("", true, "^https://github.com/org/", "https://idp", true)
	if err != nil || s.Keyless.Identity != "^https://github.com/org/" || s.Keyless.Issuer != "https://idp" {
		t.Errorf("keyless narrowed: %+v, %v", s, err)
	}

	// Neither: nothing is signed.
	if s, err := NewSigning("", false, "", "", true); err != nil || s != nil {
		t.Errorf("unsigned: %+v, %v", s, err)
	}
}

func TestNewSigning_Problems(t *testing.T) {
	if _, err := NewSigning("k", true, "", "", true); err == nil || !strings.Contains(err.Error(), "not both") {
		t.Errorf("both: %v", err)
	}
	if _, err := NewSigning("", true, "(", "", true); err == nil || !strings.Contains(err.Error(), "regular expression") {
		t.Errorf("bad identity: %v", err)
	}
}
