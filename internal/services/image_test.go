package services

import (
	"strings"
	"testing"
)

func TestParse_Image(t *testing.T) {
	f, err := Parse("s.yaml", []byte(`
services:
  - { name: keycloak, build: { dockerfile: keycloak/Dockerfile },
      import: { verify: { keyless: { identity: "^https://github.com/keycloak/", issuer: "https://token.actions.githubusercontent.com" } } },
      tests: [{ name: smoke, run: "true", phase: post_build }] }
  - { name: otel, import: { verify: { key: cosign.pub } } }
  - { name: api }
`))
	if err != nil {
		t.Fatal(err)
	}
	kc, otel, api := f.Services[0], f.Services[1], f.Services[2]
	if !kc.Imports() || api.Imports() || kc.Build().Dockerfile != "keycloak/Dockerfile" {
		t.Errorf("imports: %v %v", kc.Imports(), api.Imports())
	}
	if v := kc.Verify(); v == nil || !v.Keyless || v.Identity != "^https://github.com/keycloak/" {
		t.Errorf("keyless verify: %+v", v)
	}
	if v := otel.Verify(); v == nil || v.Key != "cosign.pub" || v.Keyless {
		t.Errorf("key verify: %+v", v)
	}
	if api.Verify() != nil {
		t.Error("no verify, yet one")
	}
}

// What an import can't have fails when the file is read, its repository's
// defaults merged in.
func TestParse_ImageProblems(t *testing.T) {
	_, err := Parse("s.yaml", []byte(`
repositories:
  images: { project: { type: dotnet } }
services:
  - { repository: images, name: a, import: true }
  - { name: b, import: true, build: { target: run } }
  - { name: c, import: true, tests: [{ name: unit, run: "true" }] }
  - { name: d, import: { run: x } }
  - { name: e, import: { verify: {} } }
  - { name: f, import: { verify: { keyless: { identity: "^x" } } } }
  - { name: g, import: { verify: { key: k, keyless: { identity: "^x", issuer: i } } } }
`))
	for _, want := range []string{
		"services[0]: import: true delivers an image as it is: there's no project to build",
		"services[1]: import: true delivers its Dockerfile's one FROM: build takes only dockerfile",
		"services[2]: test unit runs before a build",
		"services[3].import.run: import takes only verify",
		"services[4].import.verify: a key, or keyless",
		"services[5].import.verify.keyless needs the identity and issuer",
		"services[6].import.verify: sign with a key or keyless, not both",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q in:\n%v", want, err)
		}
	}
}
