package services

import (
	"fmt"

	"github.com/intentd/waas/internal/sign"
)

// Signing is how images are signed, waas.yaml's deliver.signing: with a
// key, or keyless. Without it nothing is signed.
//
//	deliver:
//	  signing: { key: gcpkms://projects/p/locations/global/keyRings/r/cryptoKeys/images }
//	  signing: { keyless: { enabled: true } }
//
// Images are signed with cosign when built or promoted, and a promotion
// verifies its source image first: signed with the key, or keyless by a
// GitHub Actions workflow that ran in the same repository.
type Signing struct {
	// Key is a cosign key reference (gcpkms://, awskms://, azurekms://,
	// hashivault://, or a file). Signatures stay in the registry: nothing is
	// written to a public transparency log.
	Key string `json:"key,omitempty"`
	// Keyless signs with the workflow's GitHub identity. Each signature is
	// recorded in Sigstore's public transparency log, with the image digest
	// and the identity's organization, repository and workflow.
	Keyless *Keyless `json:"keyless,omitempty"`
	// SBOM is whether each signed image also gets its SBOM, attested the
	// same way; nil, it does. false is for where attesting costs too much;
	// the policy's signing rule can require it.
	SBOM *bool `json:"sbom,omitempty"`
}

// AttestsSBOM says whether signed images carry their SBOM.
func (s *Signing) AttestsSBOM() bool {
	return s != nil && (s.SBOM == nil || *s.SBOM)
}

// Keyless is keyless signing, and what a keyless signature must come from to
// be trusted. Enabled alone is the common case: a GitHub Actions workflow
// that ran in the same repository.
type Keyless struct {
	Enabled bool `json:"enabled"`
	// Identity narrows the signing workflows: a regular expression their
	// identity (https://github.com/<owner>/<repo>/.github/workflows/<file>@<ref>)
	// must match. Default: any.
	Identity string `json:"identity,omitempty"`
	// Issuer is the OIDC issuer; GitHub Actions' by default.
	Issuer string `json:"issuer,omitempty"`
}

// AnyGitHubWorkflow is the identity of every GitHub Actions workflow.
const AnyGitHubWorkflow = "^https://github.com/"

// GitHubIssuer is the OIDC issuer of GitHub Actions.
const GitHubIssuer = "https://token.actions.githubusercontent.com"

// NewSigning is how images are signed, from waas.yaml's deliver.signing or
// the flags it fills: with key, or keyless (identity and issuer narrowing
// whose signatures a promotion trusts; default any GitHub Actions workflow
// of the repository); nil when neither, nothing is signed. sbom false signs
// without attesting the SBOM.
func NewSigning(key string, keyless bool, identity, issuer string, sbom bool) (*Signing, error) {
	if err := sign.Check(key, keyless, identity); err != nil {
		return nil, fmt.Errorf("signing: %w", err)
	}
	if key == "" && !keyless {
		return nil, nil
	}
	s := &Signing{Key: key}
	if !sbom {
		s.SBOM = &sbom
	}
	if keyless {
		if identity == "" {
			identity = AnyGitHubWorkflow
		}
		if issuer == "" {
			issuer = GitHubIssuer
		}
		s.Keyless = &Keyless{Enabled: true, Identity: identity, Issuer: issuer}
	}
	return s, nil
}

// String says how images are signed.
func (s *Signing) String() string {
	switch {
	case s == nil:
		return "not signed"
	case s.Key != "":
		return fmt.Sprintf("signed with %s", s.Key)
	case s.Keyless.Identity == AnyGitHubWorkflow:
		return "signed keyless, trusted from this repository's workflows"
	default:
		return fmt.Sprintf("signed keyless, trusted from this repository's workflows matching %s", s.Keyless.Identity)
	}
}
