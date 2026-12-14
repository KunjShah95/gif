package main

import (
	"fmt"
	"os"

	"github.com/KunjShah95/gif/internal/extensions"
	"github.com/KunjShah95/gif/internal/tools"
)

// loadExtensionsFor expands explicit -extension paths, adds discovered
// extensions (user dir always; workspace only when trusted), loads them
// with the native tool catalogue as the gif.tools bridge, and reports
// warnings/counts on stderr. Explicit path errors are fatal.
func loadExtensionsFor(paths []string, root string, trusted bool) ([]*extensions.Extension, error) {
	extPaths, err := extensions.ExpandPaths(paths)
	if err != nil {
		return nil, err
	}
	extPaths = append(extPaths, extensions.Discover(root, homeDir(), trusted)...)
	if len(extPaths) == 0 {
		return nil, nil
	}
	var bridge []extensions.ToolDef
	for _, ts := range tools.Schemas() {
		bridge = append(bridge, extensions.ToolDef{Name: ts.Name, Description: ts.Description, Parameters: ts.Parameters})
	}
	loaded, warnings := extensions.LoadFiles(extPaths, extensions.Options{Tools: bridge})
	for _, w := range warnings {
		fmt.Fprintf(os.Stderr, "[extensions] %s\n", w)
	}
	if len(loaded) > 0 {
		fmt.Fprintf(os.Stderr, "[extensions] loaded %d extension(s)\n", len(loaded))
	}
	return loaded, nil
}
