// Package sign signs images and verifies their signatures, by digest: a
// tag can be moved to other content, a digest can't. Cosign does the
// signing, through internal/command: with a key (KMS or a file; nothing goes
// to a public transparency log), or keyless with the CI's OIDC identity
// (recorded in Sigstore's public log). Cosign finds the identity itself:
// GitHub Actions' token from the job (id-token: write), anywhere else the
// token in SIGSTORE_ID_TOKEN, such as a GitLab id_tokens entry with the
// audience sigstore.
package sign

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/google/go-containerregistry/pkg/name"

	"github.com/intentd/waas/internal/command"
)

// Signer signs an image, given by digest: name@sha256:…, and attests its
// SBOM.
type Signer interface {
	Sign(ctx context.Context, ref string) error
	// Attest attaches the image's SBOM, the CycloneDX file sbom, as an
	// attestation signed the way the image is.
	Attest(ctx context.Context, ref, sbom string) error
}

// Verifier checks an image's signature, given by digest. An image without
// a valid signature is an error.
type Verifier interface {
	Verify(ctx context.Context, ref string) error
}

// Key signs and verifies with a cosign key reference: gcpkms://…,
// awskms://…, hashivault://…, or a file (its password in COSIGN_PASSWORD).
// For verifying, a file may be the public key, or the private key Sign uses:
// Verify checks with its public half.
type Key struct{ Ref string }

var (
	_ Signer   = Key{}
	_ Verifier = Key{}
)

// Sign keeps the signature out of the transparency log. Cosign 3 takes the
// log from a signing config by default and refuses --tlog-upload=false with
// one, so the config is turned off: cosign 2.6 or later.
func (k Key) Sign(ctx context.Context, ref string) error {
	return cosign(ctx, "sign", "--yes", "--key", k.Ref, "--use-signing-config=false", "--tlog-upload=false", ref)
}

func (k Key) Attest(ctx context.Context, ref, sbom string) error {
	return cosign(ctx, "attest", "--yes", "--key", k.Ref, "--use-signing-config=false", "--tlog-upload=false",
		"--type", "cyclonedx", "--predicate", sbom, ref)
}

func (k Key) Verify(ctx context.Context, ref string) error {
	key, done, err := k.public(ctx)
	if err != nil {
		return err
	}
	defer done()
	return cosign(ctx, "verify", "--key", key, "--insecure-ignore-tlog=true", ref)
}

// public is the key to verify with, and what removes it once verified. A
// KMS reference verifies as it signs, and a public key file is one already.
// Cosign verifies only with a public key, so a private key file's public
// half is written to a temporary file, by cosign public-key.
func (k Key) public(ctx context.Context) (string, func(), error) {
	none := func() {}
	if strings.Contains(k.Ref, "://") {
		return k.Ref, none, nil
	}
	pem, err := os.ReadFile(k.Ref)
	if err != nil || !bytes.Contains(pem, []byte("PRIVATE KEY")) {
		// A file that can't be read is cosign's to report.
		return k.Ref, none, nil
	}
	pub, err := command.Output(ctx, command.Args("cosign", "public-key", "--key", k.Ref))
	if err != nil {
		return "", nil, fmt.Errorf("the public key of %s: %w", k.Ref, err)
	}
	f, err := os.CreateTemp("", "waas-*.pub")
	if err != nil {
		return "", nil, err
	}
	done := func() { os.Remove(f.Name()) }
	_, err = f.WriteString(pub + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		done()
		return "", nil, err
	}
	return f.Name(), done, nil
}

// Keyless signs with the CI's OIDC identity, and verifies that one matching
// Identity, from Issuer, signed.
type Keyless struct {
	// Identity is a regular expression the signer's identity must match:
	// for GitHub Actions the workflow's URL, for GitLab the project's.
	Identity string
	// Issuer is the OIDC issuer: https://token.actions.githubusercontent.com,
	// https://gitlab.com, ….
	Issuer string
	// Repository, when set, is the owner/name the signing GitHub Actions
	// workflow ran in: a claim GitHub's certificates alone carry.
	Repository string
}

var (
	_ Signer   = Keyless{}
	_ Verifier = Keyless{}
)

func (Keyless) Sign(ctx context.Context, ref string) error {
	return cosign(ctx, "sign", "--yes", ref)
}

func (Keyless) Attest(ctx context.Context, ref, sbom string) error {
	return cosign(ctx, "attest", "--yes", "--type", "cyclonedx", "--predicate", sbom, ref)
}

func (k Keyless) Verify(ctx context.Context, ref string) error {
	if k.Identity == "" || k.Issuer == "" {
		return fmt.Errorf("verifying keyless needs the signer's identity and issuer")
	}
	args := []string{"verify", "--certificate-identity-regexp", k.Identity, "--certificate-oidc-issuer", k.Issuer}
	if k.Repository != "" {
		args = append(args, "--certificate-github-workflow-repository", k.Repository)
	}
	return cosign(ctx, append(args, ref)...)
}

// None signs nothing, and takes every image as verified: signing is off.
type None struct{}

var (
	_ Signer   = None{}
	_ Verifier = None{}
)

func (None) Sign(context.Context, string) error           { return nil }
func (None) Attest(context.Context, string, string) error { return nil }
func (None) Verify(context.Context, string) error         { return nil }

// cosign runs cosign; failing, the error names the command and ends with
// its output.
func cosign(ctx context.Context, args ...string) error {
	return command.Exec(ctx, command.Args("cosign", args...))
}

// ByDigest is image, name:tag or name@digest, as name@digest: digest, the
// one the registry gives, replaces any tag or digest it had.
func ByDigest(image, digest string, opts ...name.Option) (string, error) {
	if !strings.HasPrefix(digest, "sha256:") {
		return "", fmt.Errorf("%q is not a digest", digest)
	}
	ref, err := name.ParseReference(image, opts...)
	if err != nil {
		return "", fmt.Errorf("%q is not an image reference: %w", image, err)
	}
	return ref.Context().Name() + "@" + digest, nil
}

// Check checks signing settings: a key or keyless, not both, and a keyless
// identity that is a regular expression.
func Check(key string, keyless bool, identity string) error {
	if key != "" && keyless {
		return fmt.Errorf("sign with a key or keyless, not both")
	}
	if _, err := regexp.Compile(identity); keyless && err != nil {
		return fmt.Errorf("identity %q must be a regular expression of the workflows trusted to sign: %w", identity, err)
	}
	return nil
}

// From is the signer and verifier a configuration asks for: a key, keyless
// (verifying identity from issuer, and with repository GitHub's workflow
// repository claim), or neither, None.
func From(key string, keyless bool, identity, issuer, repository string) (Signer, Verifier, error) {
	switch {
	case key != "" && keyless:
		return nil, nil, fmt.Errorf("sign with a key or keyless, not both")
	case key != "":
		return Key{Ref: key}, Key{Ref: key}, nil
	case keyless:
		return Keyless{}, Keyless{Identity: identity, Issuer: issuer, Repository: repository}, nil
	}
	return None{}, None{}, nil
}
