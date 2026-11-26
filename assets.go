package pdftools

import (
	"embed"
	"io/fs"
)

// FrontendAssets embeds the offline Wails UI from frontend/dist.
//
//go:embed all:frontend/dist
var FrontendAssets embed.FS

// AppIcon embeds the application PNG icon.
//
//go:embed assets/appicon.png
var AppIcon []byte

// ThirdPartyLicenses embeds the full third-party open-source license notices.
//
//go:embed assets/THIRD_PARTY_LICENSES.txt
var ThirdPartyLicenses string

// FrontendDistFS returns the embedded static frontend filesystem rooted at frontend/dist.
func FrontendDistFS() (fs.FS, error) {
	return fs.Sub(FrontendAssets, "frontend/dist")
}
