package vectorsrust

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/grpcrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

type Grant struct {
	Port  string
	Rpc   string
	Reply cellmanifest.Message
}

type grantView struct {
	Type    string
	Path    string
	Prefix  string
	Message grpcrust.Message
}

func GrantOfCell(crateDir, cell string) (*Grant, error) {
	path := filepath.Join(crateDir, "src", cell, cellmanifest.FileName)

	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil, nil
	}

	m, err := cellmanifest.Read(path)
	if err != nil {
		return nil, fmt.Errorf("reading the grant of cell %q: %w", cell, err)
	}

	gate, calls := rpcCallingAdapter(m)
	if !calls {
		return nil, nil
	}

	manifests, err := cellmanifest.ReadAll(filepath.Join(crateDir, "src"))
	if err != nil {
		return nil, fmt.Errorf("reading the grant of cell %q: %w", cell, err)
	}

	carried := []string{}

	for _, other := range manifests {
		for _, port := range other.Provides.Ports {
			for _, rpc := range port.Rpcs {
				if port.Trait == gate.Ports[0] && rpc.Name == gate.Rpc {
					return &Grant{Port: port.Trait, Rpc: rpc.Name, Reply: rpc.Reply}, nil
				}

				carried = append(carried, port.Trait+"."+rpc.Name)
			}
		}
	}

	sort.Strings(carried)

	listed := "none"
	if len(carried) > 0 {
		listed = strings.Join(carried, ", ")
	}

	return nil, fmt.Errorf(
		"reading the grant of cell %q: the gate calls rpc %q on port %q and no cell manifest carries it, the manifests carry %s",
		cell, gate.Rpc, gate.Ports[0], listed,
	)
}

func rpcCallingAdapter(m cellmanifest.Manifest) (cellmanifest.Adapter, bool) {
	for _, adapter := range m.Provides.Adapters {
		if adapter.Rpc != "" && len(adapter.Ports) == 1 {
			return adapter, true
		}
	}

	return cellmanifest.Adapter{}, false
}

func buildGrantView(grant *Grant, crate string) *grantView {
	if grant == nil {
		return nil
	}

	prefix := crate + "::" + grant.Reply.Module
	message := grpcrust.Message{Name: grant.Reply.Type}

	for _, f := range grant.Reply.Fields {
		message.Fields = append(message.Fields, grpcrust.Field{
			Name:     f.Name,
			Number:   f.Number,
			Kind:     grpcrust.FieldKind(f.Kind),
			Repeated: f.Repeated,
			Scalar:   f.Scalar,
			Message:  f.Message,
		})
	}

	return &grantView{
		Type:    grant.Reply.Type,
		Path:    prefix + "::" + grant.Reply.Type,
		Prefix:  prefix,
		Message: message,
	}
}
