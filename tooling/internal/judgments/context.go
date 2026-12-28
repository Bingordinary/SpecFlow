package judgments

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/repopath"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specpaths"
)

// SpecContext identifies the unit's complete active spec content independently
// of its layer. Region dependencies still decide which judgments must rerun;
// this identity only separates their current accepted decisions.
func SpecContext(root, unit, layer string) (string, error) {
	if err := specpaths.ValidateTargetName("unit", unit); err != nil {
		return "", err
	}
	if layer != "candidate" && layer != "stable" {
		return "", fmt.Errorf("invalid item spec layer %q", layer)
	}
	path := filepath.Join(root, filepath.FromSlash("docs/specs/units/"+layer), "unit_"+unit+".md")
	canonical, err := repopath.Canonical(root, path)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(canonical)))
	if err != nil {
		return "", err
	}
	// Use the declared own-spec name rather than a layer-specific path.
	entry := "unit_" + unit + ".md=" + Digest([]byte(specpaths.NormalizeText(string(data))))
	return Digest([]byte(entry)), nil
}
