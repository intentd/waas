package sign

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	ggcr "github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"

	"github.com/intentd/waas/internal/command"
)

const ref = "reg.example/shop/api@sha256:0000000000000000000000000000000000000000000000000000000000000000"

// args runs f with cosign faked, and returns what it ran cosign with.
func args(t *testing.T, exit int, f func() error) ([]string, error) {
	t.Helper()
	var got []string
	defer command.Fake(func(c command.Command) command.Result {
		got = c.Args
		return command.Result{ExitCode: exit, Output: "no signatures found"}
	})()
	err := f()
	return got, err
}

func TestCosignArgs(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		run  func() error
		want string
	}{
		{"key sign", func() error { return Key{Ref: "gcpkms://k"}.Sign(ctx, ref) },
			"cosign sign --yes --key gcpkms://k --use-signing-config=false --tlog-upload=false " + ref},
		{"key verify", func() error { return Key{Ref: "cosign.pub"}.Verify(ctx, ref) },
			"cosign verify --key cosign.pub --insecure-ignore-tlog=true " + ref},
		{"key attest", func() error { return Key{Ref: "gcpkms://k"}.Attest(ctx, ref, "sbom.json") },
			"cosign attest --yes --key gcpkms://k --use-signing-config=false --tlog-upload=false --type cyclonedx --predicate sbom.json " + ref},
		{"keyless sign", func() error { return Keyless{}.Sign(ctx, ref) },
			"cosign sign --yes " + ref},
		{"keyless attest", func() error { return Keyless{}.Attest(ctx, ref, "sbom.json") },
			"cosign attest --yes --type cyclonedx --predicate sbom.json " + ref},
		{"keyless verify", func() error {
			return Keyless{Identity: "^https://gitlab.com/shop/", Issuer: "https://gitlab.com"}.Verify(ctx, ref)
		}, "cosign verify --certificate-identity-regexp ^https://gitlab.com/shop/ --certificate-oidc-issuer https://gitlab.com " + ref},
		{"keyless verify, GitHub repository", func() error {
			return Keyless{Identity: "^https://github.com/", Issuer: "https://token.actions.githubusercontent.com", Repository: "shop/api"}.Verify(ctx, ref)
		}, "cosign verify --certificate-identity-regexp ^https://github.com/ --certificate-oidc-issuer https://token.actions.githubusercontent.com --certificate-github-workflow-repository shop/api " + ref},
	} {
		got, err := args(t, 0, tc.run)
		if err != nil || strings.Join(got, " ") != tc.want {
			t.Errorf("%s: %v, %v\nwant %s", tc.name, got, err, tc.want)
		}
	}

	// A failure names cosign and ends with what it said.
	if _, err := args(t, 1, func() error { return Key{Ref: "k"}.Verify(ctx, ref) }); err == nil || !strings.Contains(err.Error(), "no signatures found") {
		t.Errorf("failure: %v", err)
	}
	// Keyless verifying with no identity runs nothing.
	got, err := args(t, 0, func() error { return Keyless{}.Verify(ctx, ref) })
	if err == nil || got != nil {
		t.Errorf("keyless without an identity: ran %v, %v", got, err)
	}
	// None runs nothing.
	got, _ = args(t, 0, func() error {
		return errors.Join(None{}.Sign(ctx, ref), None{}.Attest(ctx, ref, "sbom.json"), None{}.Verify(ctx, ref))
	})
	if got != nil {
		t.Errorf("none ran %v", got)
	}
}

// A private key file verifies with its public half: cosign verify takes
// only a public key.
func TestVerifyPrivateKeyFile(t *testing.T) {
	dir := t.TempDir()
	private := filepath.Join(dir, "cosign.key")
	if err := os.WriteFile(private, []byte("-----BEGIN ENCRYPTED SIGSTORE PRIVATE KEY-----\nx\n-----END ENCRYPTED SIGSTORE PRIVATE KEY-----\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	const pub = "-----BEGIN PUBLIC KEY-----\ny\n-----END PUBLIC KEY-----"
	var ran [][]string
	var verifiedWith string
	defer command.Fake(func(c command.Command) command.Result {
		ran = append(ran, c.Args)
		if c.Args[1] == "public-key" {
			return command.Result{Stdout: pub + "\n"}
		}
		verifiedWith = c.Args[3]
		if strings.HasSuffix(verifiedWith, ".pub") && !strings.HasPrefix(verifiedWith, dir) {
			// The private key's public half, while it's verified with.
			if got, err := os.ReadFile(verifiedWith); err != nil || string(got) != pub+"\n" {
				t.Errorf("verified with %s: %q, %v", verifiedWith, got, err)
			}
		}
		return command.Result{}
	})()

	if err := (Key{Ref: private}).Verify(context.Background(), ref); err != nil {
		t.Fatal(err)
	}
	if len(ran) != 2 || strings.Join(ran[0], " ") != "cosign public-key --key "+private ||
		strings.Join(ran[1], " ") != "cosign verify --key "+verifiedWith+" --insecure-ignore-tlog=true "+ref {
		t.Errorf("ran %v", ran)
	}
	if _, err := os.Stat(verifiedWith); !os.IsNotExist(err) {
		t.Errorf("the public key is left at %s: %v", verifiedWith, err)
	}

	// A public key file, and a KMS key, verify as they are.
	public := filepath.Join(dir, "cosign.pub")
	if err := os.WriteFile(public, []byte(pub), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{public, "gcpkms://k"} {
		ran = nil
		if err := (Key{Ref: k}).Verify(context.Background(), ref); err != nil || len(ran) != 1 || ran[0][3] != k {
			t.Errorf("%s: ran %v, %v", k, ran, err)
		}
	}
}

func TestByDigest(t *testing.T) {
	d := "sha256:" + strings.Repeat("a", 64)
	for in, want := range map[string]string{
		"reg.example/shop/api:build-1":                           "reg.example/shop/api@" + d,
		"localhost:5000/shop/api:build-1":                        "localhost:5000/shop/api@" + d,
		"reg.example/shop/api@sha256:" + strings.Repeat("b", 64): "reg.example/shop/api@" + d,
		"reg.example/shop/api":                                   "reg.example/shop/api@" + d,
	} {
		if got, err := ByDigest(in, d); err != nil || got != want {
			t.Errorf("ByDigest(%s) = %s, %v; want %s", in, got, err, want)
		}
	}
	if _, err := ByDigest("reg.example/shop/api:1", "latest"); err == nil {
		t.Error("not a digest: no error")
	}
}

// TestCosign signs and verifies with the real cosign and a test key,
// against a registry in memory. It runs where cosign is installed, as in CI.
func TestCosign(t *testing.T) {
	ctx := context.Background()
	if !command.Succeeds(ctx, command.Args("cosign", "version")) {
		t.Skip("cosign not installed")
	}
	dir := t.TempDir()
	t.Setenv("COSIGN_PASSWORD", "test")
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	if err := command.Exec(ctx, command.Command{Args: []string{"cosign", "generate-key-pair"}, Dir: dir}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(ggcr.New())
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")

	push := func(tag string) string {
		t.Helper()
		img, err := random.Image(64, 1)
		if err != nil {
			t.Fatal(err)
		}
		r, err := name.ParseReference(host+"/shop/api:"+tag, name.Insecure)
		if err != nil {
			t.Fatal(err)
		}
		if err := remote.Write(r, img); err != nil {
			t.Fatal(err)
		}
		d, err := img.Digest()
		if err != nil {
			t.Fatal(err)
		}
		return host + "/shop/api@" + d.String()
	}
	signed, unsigned := push("signed"), push("unsigned")

	key := Key{Ref: filepath.Join(dir, "cosign.key")}
	if err := key.Sign(ctx, signed); err != nil {
		t.Fatal(err)
	}
	pub := Key{Ref: filepath.Join(dir, "cosign.pub")}
	if err := pub.Verify(ctx, signed); err != nil {
		t.Errorf("verifying the signed image: %v", err)
	}
	if err := pub.Verify(ctx, unsigned); err == nil {
		t.Error("the unsigned image verified")
	}
}
