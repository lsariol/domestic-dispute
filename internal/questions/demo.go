package questions

import (
	"embed"
	"io/fs"
)

// demoFiles is a small made-up catalogue for development and tests.
//
//go:embed demo/*.json
var demoFiles embed.FS

// Demo loads the built-in made-up catalogue.
func Demo() (*Bank, Report, error) {
	sub, err := fs.Sub(demoFiles, "demo")
	if err != nil {
		return nil, Report{}, err
	}
	return LoadFS(sub, "demo")
}
