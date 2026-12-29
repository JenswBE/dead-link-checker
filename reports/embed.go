package reports

import (
	"embed"
	"html/template"
	"strings"
)

//go:embed simple_nl.html.go.tmpl
//go:embed technical_en.html.go.tmpl
var Reports embed.FS

// NewTemplate gives embedded and user-provided reports the same helpers.
func NewTemplate(name string) *template.Template {
	return template.New(name).Funcs(template.FuncMap{
		"hasPrefix": strings.HasPrefix,
	})
}
