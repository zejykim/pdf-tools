package pdftools

import "embed"

// FrontendAssets embeds the offline Wails UI from frontend/dist.
//
//go:embed all:frontend/dist
var FrontendAssets embed.FS

