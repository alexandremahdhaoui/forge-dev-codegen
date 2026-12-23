package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/layoutports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/udprust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorsrust"
)

func main() {
	if err := run(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}

func run(crate string) error {
	rest, err := os.ReadFile(filepath.Join(crate, "rest.yaml"))
	if err != nil {
		return err
	}

	restFiles, err := restrust.Generate(rest, restrust.Options{Service: "sample", SrcDir: crate})
	if err != nil {
		return err
	}

	for _, file := range restFiles {
		if err := write(filepath.Join(crate, "src", "rest", file.Path), file.Content); err != nil {
			return err
		}
	}

	declaration, err := os.ReadFile(filepath.Join(crate, "src", "udp", vectorsrust.CellConfigFile))
	if err != nil {
		return err
	}

	var cell struct {
		Layout map[string]interface{} `json:"layout"`
	}

	if err := yaml.Unmarshal(declaration, &cell); err != nil {
		return err
	}

	ports, err := layoutports.Read(cell.Layout)
	if err != nil {
		return err
	}

	proto, err := os.ReadFile(filepath.Join(crate, "udp.proto"))
	if err != nil {
		return err
	}

	udpFiles, err := udprust.Generate(proto, udprust.Options{Service: "sample", Ports: ports, SrcDir: crate})
	if err != nil {
		return err
	}

	for _, file := range udpFiles {
		if err := write(filepath.Join(crate, "src", "udp", file.Path), file.Content); err != nil {
			return err
		}
	}

	seeded, err := vectorsrust.SeededPortOfCell(crate, "udp")
	if err != nil {
		return err
	}

	fmt.Printf("%+v\n", *seeded)

	return nil
}

func write(file, content string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}

	return os.WriteFile(file, []byte(content), 0o644)
}
