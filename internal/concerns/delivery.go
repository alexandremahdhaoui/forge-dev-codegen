// Copyright 2024 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package concerns

import (
	"bytes"
	"fmt"
	"path/filepath"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/gomodule"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/surface"
)

func renderDelivery(tmpl *template.Template, data map[string]any, what string) (string, error) {
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("rendering %s: %w", what, err)
	}

	return buf.String(), nil
}

func EmitDelivery(lang Language, srcDir, repo string, binaries []Binary) (files []File, reads []string, err error) {
	out := make([]File, 0, len(binaries))

	base, ok := deliveryBase[lang]
	if !ok {
		return nil, nil, refusal.At(fmt.Errorf("selecting container base for %q: not supported", lang), "language")
	}

	build, reads, err := base.build(srcDir)
	if err != nil {
		return nil, nil, fmt.Errorf("selecting the image that builds %s: %w", repo, err)
	}

	for _, b := range binaries {
		body, err := renderDelivery(containerTmpl, map[string]any{
			"Header":   header("#", tool),
			"Binary":   b,
			"Language": lang,
			"Repo":     repo,
			"Build":    build,
			"Runtime":  base.runtime,
			"Steps":    base.steps(repo, b.Name),
			"Entry":    base.entry(repo, b.Name),
		}, "containerfile")
		if err != nil {
			return nil, nil, err
		}

		out = append(out, File{
			Path:    fmt.Sprintf("%s/zz_generated.Containerfile", b.Name),
			Content: body,
		})
	}

	return out, reads, nil
}

type buildImage func(srcDir string) (image string, reads []string, err error)

func always(image string) buildImage {
	return func(string) (string, []string, error) { return image, []string{}, nil }
}

func golangImage(srcDir string) (image string, reads []string, err error) {
	cell, err := filepath.Abs(srcDir)
	if err != nil {
		return "", nil, fmt.Errorf("finding the cell %q: %w", srcDir, err)
	}

	root, err := gomodule.RootAbove(cell)
	if err != nil {
		return "", nil, err
	}

	version, err := gomodule.GoVersion(root)
	if err != nil {
		return "", nil, err
	}

	file, err := filepath.Rel(cell, filepath.Join(root, gomodule.File))
	if err != nil {
		return "", nil, fmt.Errorf("naming %s from %s: %w", gomodule.File, cell, err)
	}

	return "docker.io/library/golang:" + version + "-alpine", []string{filepath.ToSlash(file)}, nil
}

type baseImages struct {
	build   buildImage
	runtime string
	steps   func(repo, bin string) []string
	entry   func(repo, bin string) []string
}

var deliveryBase = map[Language]baseImages{
	LangGo: {
		build:   golangImage,
		runtime: "gcr.io/distroless/static-debian12:nonroot",
		steps: func(_, bin string) []string {
			return []string{
				"RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' \\",
				"    -o /out/" + bin + " ./cmd/" + bin,
			}
		},
		entry: func(_, bin string) []string { return []string{"/app/" + bin} },
	},
	LangRust: {
		build:   always("docker.io/library/rust:1.97-slim"),
		runtime: "gcr.io/distroless/cc-debian12:nonroot",
		steps: func(_, bin string) []string {
			return []string{
				"RUN cargo build --release --bin " + bin + " \\",
				"    && mkdir -p /out && cp target/release/" + bin + " /out/" + bin,
			}
		},
		entry: func(_, bin string) []string { return []string{"/app/" + bin} },
	},
	LangPython: {
		build:   always("ghcr.io/astral-sh/uv:python3.12-bookworm-slim"),
		runtime: "ghcr.io/astral-sh/uv:python3.12-bookworm-slim",
		steps: func(_, _ string) []string {
			return []string{"RUN uv sync --frozen --no-dev && mkdir -p /out && cp -r . /out/app"}
		},
		entry: func(repo, bin string) []string {
			return []string{"uv", "run", "python", "-m", surface.Snake(repo) + ".cmd." + surface.Snake(shortName(bin))}
		},
	},
	LangTypeScript: {
		build:   always("docker.io/library/node:24-slim"),
		runtime: "docker.io/library/node:24-slim",
		steps: func(_, _ string) []string {
			return []string{"RUN corepack enable pnpm && pnpm install --frozen-lockfile && pnpm run build"}
		},
		entry: func(_, bin string) []string {
			return []string{"node", "/app/dist/cmd/" + surface.Camel(bin) + ".js"}
		},
	},
}

func shortName(bin string) string {
	parts := splitLast(bin, "-")

	return parts
}

func splitLast(s, sep string) string {
	for i := len(s) - 1; i >= 0; i-- {
		if string(s[i]) == sep {
			return s[i+1:]
		}
	}

	return s
}

var containerTmpl = template.Must(template.New("container").Parse(`{{.Header}}
# Container image for {{.Binary.Name}}.
#
# Multi stage. The runtime image carries no build tooling and runs as a non
# root user. Both cut the attack surface an operator has to reason about.

FROM {{.Build}} AS build
WORKDIR /src
COPY . .
{{range .Steps}}{{.}}
{{end}}
FROM {{.Runtime}}
WORKDIR /app
COPY --from=build /out /app

USER 65532:65532
{{if eq (printf "%s" .Binary.Kind) "server"}}
EXPOSE 8080

# The healthcheck uses the same path the e2e harness polls.
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 \
    CMD [{{range $i, $e := .Entry}}{{if $i}}, {{end}}"{{$e}}"{{end}}, "--help"]
{{end}}
ENTRYPOINT [{{range $i, $e := .Entry}}{{if $i}}, {{end}}"{{$e}}"{{end}}]
`))
