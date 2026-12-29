package ebb

// SupportStatement is the vendor page read for a component with release lines
// that have no end date.
type SupportStatement struct {
	URL        string `json:"url"`
	AccessedAt string `json:"accessedAt"`
}

// What a vendor says about those lines, as in the TypeScript library
// (velella-sh/ebb, decision 0015). listed is empty when the vendor names none.
var supportStatements = func() map[string]struct{ listed, url string } {
	type statement = struct{ listed, url string }
	magento := statement{url: "https://www.adobe.com/content/dam/cc/en/legal/terms/enterprise/pdfs/Adobe-Commerce-Software-Lifecycle-Policy.pdf"}
	return map[string]statement{
		"pkg:generic/ghc":                                {"vers:semver/>=9.6.0|<9.15.0-0", "https://gitlab.haskell.org/ghc/ghc/-/wikis/GHC-Status"},
		"pkg:chocolatey/unity":                           {"vers:intdot/>=6000.3|<6000.4", "https://unity.com/releases/unity-6/support"},
		"pkg:generic/unreal-engine":                      {url: "https://dev.epicgames.com/documentation/en-us/unreal-engine/unreal-engine-releases"},
		"pkg:generic/r":                                  {url: "https://developer.r-project.org/"},
		"pkg:generic/zig":                                {url: "https://ziglang.org/download/"},
		"pkg:github/julialang/julia":                     {"vers:semver/>=1.10.0|<1.11.0-0|>=1.13.0|<1.14.0-0", "https://julialang.org/downloads/support/"},
		"pkg:github/wordpress/wordpress-develop":         {"vers:semver/>=7.2.0|<7.3.0-0", "https://wordpress.org/documentation/article/supported-versions/"},
		"pkg:composer/magento/product-community-edition": magento,
		"pkg:github/magento/magento2":                    magento,
	}
}()

const statementsRead = "2026-12-29"
