package specvalidation

import (
	"fmt"
	"strings"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/contenthash"
)

// CheckFrontmatterRegionPurity verifies that the region before the first ##
// heading holds only the YAML block, the # title, and blank lines — stray
// prose there belongs to no section region and fails closed region
// declarations.
func CheckFrontmatterRegionPurity(content string) CheckResult {
	regions := contenthash.SectionRegions(content)
	if len(regions) == 0 || regions[0].Heading != "" {
		return CheckResult{Name: "Frontmatter region purity", Status: Pass}
	}
	front := regions[0]
	inYAML := false
	for i, line := range strings.Split(front.Text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "---") {
			inYAML = !inYAML
			continue
		}
		if inYAML || trimmed == "" || strings.HasPrefix(trimmed, "# ") {
			continue
		}
		return CheckResult{
			Name:    "Frontmatter region purity",
			Status:  Fail,
			Details: fmt.Sprintf("stray content before the first ## heading (line %d): %q — the frontmatter region holds only the YAML block, the # title, and blank lines; move the content into a section", front.Start+i, trimmed),
		}
	}
	return CheckResult{Name: "Frontmatter region purity", Status: Pass}
}
