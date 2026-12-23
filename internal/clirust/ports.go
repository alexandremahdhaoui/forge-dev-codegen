package clirust

import (
	"fmt"
	"maps"
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
)

func resolvePorts(s spec) (portkinds.CommandPorts, error) {
	kinds, err := portkinds.Embedded()
	if err != nil {
		return portkinds.CommandPorts{}, fmt.Errorf("loading the port kinds: %w", err)
	}

	cell := portkinds.CommandCell{Tool: s.Tool}

	for _, name := range slices.Sorted(maps.Keys(s.Properties)) {
		format, _ := s.Properties[name]["format"].(string)
		cell.Parameters = append(cell.Parameters, portkinds.Parameter{Name: name, Format: format})
	}

	for _, c := range s.Commands {
		cell.Commands = append(cell.Commands, portkinds.Command{Name: c.Name, Ports: c.Kinds})
	}

	return kinds.ResolveCommands("rust", cell)
}
