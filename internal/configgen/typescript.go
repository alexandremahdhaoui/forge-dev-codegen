package configgen

import (
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/surface"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

func emitTypeScript(b Binary) (File, error) {
	if err := refuseRustOnly(LangTypeScript, b); err != nil {
		return File{}, err
	}

	return render(tsTmpl, "zz_generated.config.ts", map[string]any{"Header": header("//"), "Binary": b})
}

var tsFuncs = template.FuncMap{
	"pascal": rustname.Pascal,
	"camel":  surface.Camel,
	"quote":  quote,
	"tstype": func(t Type) string {
		switch t {
		case TypeInt, TypeDuration:
			return "number"
		case TypeBool:
			return "boolean"
		default:
			return "string"
		}
	},
}

var tsTmpl = template.Must(template.New("ts").Funcs(tsFuncs).Parse(`{{.Header}}
// Precedence is flag then env then default. Durations are integer milliseconds.

export class ConfigError extends Error {}
export class MissingRequiredError extends ConfigError {}
export class UnknownFlagError extends ConfigError {}

const UNIT_MS: Record<string, number> = {
  ns: 1e-6,
  us: 1e-3,
  ms: 1,
  s: 1000,
  m: 60000,
  h: 3600000,
};

/** Parse a Go style duration into whole milliseconds. */
function parseDurationMs(raw: string): number {
  const m = /^(\d+(?:\.\d+)?)(ns|us|ms|s|m|h)$/.exec(raw.trim());
  if (m === null) {
    throw new ConfigError(` + "`parsing duration ${JSON.stringify(raw)}`" + `);
  }

  return Math.trunc(Number(m[1]) * UNIT_MS[m[2]!]!);
}

/** Accept the same spellings as Go strconv.ParseBool. */
function parseBool(raw: string): boolean {
  const low = raw.trim().toLowerCase();
  if (low === "1" || low === "t" || low === "true") return true;
  if (low === "0" || low === "f" || low === "false") return false;

  throw new ConfigError(` + "`parsing bool ${JSON.stringify(raw)}`" + `);
}

/** Parse an integer and reject anything that is not a whole number. */
function parseInt10(name: string, raw: string): number {
  if (!/^[+-]?\d+$/.test(raw.trim())) {
    throw new ConfigError(` + "`parsing ${name} ${JSON.stringify(raw)} as int`" + `);
  }

  return Number(raw.trim());
}

/** Read --key=value and --key value and bare --flag for booleans. */
function parseFlags(args: readonly string[], known: Record<string, boolean>): Record<string, string> {
  const out: Record<string, string> = {};

  for (let i = 0; i < args.length; i += 1) {
    const arg = args[i]!;
    if (!arg.startsWith("--")) continue;

    const body = arg.slice(2);
    const eq = body.indexOf("=");
    const name = eq === -1 ? body : body.slice(0, eq);

    if (!Object.hasOwn(known, name)) {
      throw new UnknownFlagError(` + "`checking flag ${JSON.stringify(name)}`" + `);
    }

    if (eq !== -1) {
      out[name] = body.slice(eq + 1);
    } else if (known[name]) {
      out[name] = "true";
    } else if (i + 1 < args.length) {
      i += 1;
      out[name] = args[i]!;
    } else {
      throw new ConfigError(` + "`reading flag ${JSON.stringify(name)}: missing value`" + `);
    }
  }

  return out;
}
{{with .Binary}}
/** Config for {{.Name}}. */
export type {{pascal .Name}}Config = {
{{- range .Config}}
  /** {{.Doc}} */
  readonly {{camel .Name}}: {{tstype .Type}};
{{- end}}
};

/** Resolve config for {{.Name}} from flags then env then defaults. */
export function load{{pascal .Name}}Config(args: readonly string[]): {{pascal .Name}}Config {
  const flags = parseFlags(args, {
{{- range .Config}}{{if .Flag}}
    {{quote .Flag}}: {{if eq (tstype .Type) "boolean"}}true{{else}}false{{end}},
{{- end}}{{end}}
  });

{{range .Config}}
  let raw{{pascal .Name}}: string | undefined = undefined;
{{- if .Flag}}
  if (Object.hasOwn(flags, {{quote .Flag}})) raw{{pascal .Name}} = flags[{{quote .Flag}}];
{{- end}}
{{- if .Env}}
  if (raw{{pascal .Name}} === undefined) raw{{pascal .Name}} = process.env[{{quote .Env}}];
{{- end}}
  if (raw{{pascal .Name}} === undefined) {
{{- if .Required}}
    throw new MissingRequiredError("resolving {{.Name}}");
{{- else}}
    raw{{pascal .Name}} = {{quote .Default}};
{{- end}}
  }
{{- if and .Secret .Required}}
  if (raw{{pascal .Name}} === "") throw new ConfigError("resolving {{.Name}}: the secret is empty");
{{- end}}
{{- end}}

  return {
{{- range .Config}}
{{- if eq (printf "%s" .Type) "duration"}}
    {{camel .Name}}: parseDurationMs(raw{{pascal .Name}}),
{{- else if eq (tstype .Type) "number"}}
    {{camel .Name}}: parseInt10({{quote .Name}}, raw{{pascal .Name}}),
{{- else if eq (tstype .Type) "boolean"}}
    {{camel .Name}}: parseBool(raw{{pascal .Name}}),
{{- else}}
    {{camel .Name}}: raw{{pascal .Name}},
{{- end}}
{{- end}}
  };
}

/** Render the resolved config in the canonical cross language form. */
export function {{camel .Name}}ConfigJson(c: {{pascal .Name}}Config): string {
  const ordered: Record<string, unknown> = {};
{{- range .Config}}
  ordered[{{quote .Name}}] = c.{{camel .Name}};
{{- end}}

  const keys = Object.keys(ordered).sort();
  const pairs = keys.map((k) => ` + "`${JSON.stringify(k)}:${JSON.stringify(ordered[k])}`" + `);

  return ` + "`{${pairs.join(\",\")}}`" + `;
}
{{end}}`))
