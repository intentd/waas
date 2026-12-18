package deliver

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// signImage signs ref, a pushed image by digest, and with d.SBOM attests
// its SBOM, signed the same way: a signed image always carries both.
func signImage(ctx context.Context, d Deps, ref string, out io.Writer) error {
	if err := d.Signer.Sign(ctx, ref); err != nil {
		return fmt.Errorf("signing %s: %w", ref, err)
	}
	fmt.Fprintln(out, "✅ Signed", ref)
	if d.SBOM == nil {
		return nil
	}
	sbom, err := d.SBOM.SBOM(ctx, ref)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "waas-sbom-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "sbom.cdx.json")
	if err := os.WriteFile(file, sbom, 0o600); err != nil {
		return err
	}
	if err := d.Signer.Attest(ctx, ref, file); err != nil {
		return fmt.Errorf("attesting the SBOM of %s: %w", ref, err)
	}
	fmt.Fprintln(out, "✅ Attested its SBOM (CycloneDX)")
	return nil
}
