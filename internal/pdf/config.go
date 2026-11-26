package pdf

import (
	pdfcpulog "github.com/pdfcpu/pdfcpu/pkg/log"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

func init() {
	// Prevent pdfcpu from emitting logs to stdout (critical for MCP --stdio)
	// and disable reading/writing user home pdfcpu config files.
	pdfcpulog.DisableLoggers()
	model.ConfigPath = "disable"
}

func newConfig(password string) *model.Configuration {
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	if password != "" {
		conf.UserPW = password
		conf.OwnerPW = password
	}
	return conf
}
