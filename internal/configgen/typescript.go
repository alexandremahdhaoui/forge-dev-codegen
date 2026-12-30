// Copyright 2026 Alexandre Mahdhaoui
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

package configgen

import (
	"slices"
	"strings"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/surface"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

func emitTypeScript(b Binary) (File, error) {
	if err := refuseCommands(LangTypeScript, b); err != nil {
		return File{}, err
	}

	view := viewOf(b, "//")
	view["Places"] = b.namesPlaces() || b.holds(Key.IsParsed)

	return render(tsTmpl, "zz_generated.config.ts", view)
}

func tsRecord(k Key) string {
	parts := []string{}

	if required := slices.DeleteFunc(slices.Clone(k.Fields), k.IsOptional); len(required) > 0 {
		parts = append(parts, "Record<"+quoted(required, " | ")+", string>")
	}

	if len(k.OptionalFields) > 0 {
		parts = append(parts, "Partial<Record<"+quoted(k.OptionalFields, " | ")+", string>>")
	}

	return "Readonly<" + strings.Join(parts, " & ") + ">"
}

func tsDefault(k Key) string {
	switch k.Type {
	case TypeList:
		return "[" + quoted(k.DefaultList, ", ") + "]"
	case TypeMap:
		entries := []string{}
		for _, name := range sortedNames(k.DefaultMap) {
			entries = append(entries, "["+Quote(name)+"]: "+Quote(k.DefaultMap[name]))
		}

		return "{ " + strings.Join(entries, ", ") + " }"
	}

	parts := []string{}

	for _, part := range k.DefaultParts() {
		if part.Key != "" {
			parts = append(parts, "value"+rustname.Pascal(part.Key))

			continue
		}

		parts = append(parts, Quote(part.Text))
	}

	return strings.Join(parts, " + ")
}

var tsFuncs = template.FuncMap{
	"pascal":  rustname.Pascal,
	"camel":   surface.Camel,
	"quote":   Quote,
	"quoted":  quoted,
	"record":  tsRecord,
	"entry":   fileEntry,
	"sources": sources,
	"names":   fileNames,
	"default": tsDefault,
	"holds": func(k Key) string {
		return "value" + rustname.Pascal(k.RequiredWhen.Key) + " === " + Quote(k.RequiredWhen.Equals)
	},
	"fieldtype": func(k Key) string {
		switch k.Type {
		case TypeEnum:
			return quoted(k.Values, " | ")
		case TypeList:
			return "readonly string[]"
		case TypeMap:
			return "Readonly<Record<string, string>>"
		case TypeRecords:
			return "readonly " + tsRecord(k) + "[]"
		case TypeInt, TypeDuration:
			return "number"
		case TypeBool:
			return "boolean"
		default:
			return "string"
		}
	},
	"parser": func(k Key) string {
		switch k.Type {
		case TypeInt:
			return "parseInt10(" + Quote(k.Name) + ", raw)"
		case TypeBool:
			return "parseBool(raw)"
		case TypeDuration:
			return "parseDurationMs(raw)"
		default:
			return ""
		}
	},
	"comment": func(text string) string {
		return strings.ReplaceAll(text, "*/", `*\/`)
	},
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
// Precedence is flag then env then {{if .File}}config file then {{end}}default. Durations are integer milliseconds.
{{- if .File}}

import { readFileSync } from "node:fs";

import { type Document, isAlias, isMap, isScalar, isSeq, LineCounter, type Node, parseDocument } from "yaml";
{{- end}}

const LOGIN = /:\/\/[^ \t\r\n]*@/g;
const QUERY = /(:\/\/[^ \t\r\n?#]*)[?#][^ \t\r\n"'\x60]*/g;

export class ConfigError extends Error {
  constructor(text: string) {
    super(text.replace(LOGIN, "://***@").replace(QUERY, "$1?***"));
  }
}
export class MissingRequiredError extends ConfigError {}
export class UnknownFlagError extends ConfigError {}
{{- if .Binary.Config}}

function gather<T>(refused: ConfigError[], read: () => T | undefined): T | undefined {
  try {
    return read();
  } catch (error) {
    if (!(error instanceof ConfigError)) throw error;
    refused.push(error);

    return undefined;
  }
}

function together(refused: readonly ConfigError[]): ConfigError {
  const [first, ...rest] = refused;

  return first !== undefined && rest.length === 0 ? first : new ConfigError(refused.map((error) => error.message).join("\n"));
}
{{- end}}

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
function parseFlags(args: readonly string[], known: Record<string, boolean>): Record<string, string{{if .Repeats}}[]{{end}}> {
  const out: Record<string, string{{if .Repeats}}[]{{end}}> = {{if .Repeats}}Object.create(null){{else}}{}{{end}};

  for (let i = 0; i < args.length; i += 1) {
    const arg = args[i]!;
    if (!arg.startsWith("--")) continue;

    const body = arg.slice(2);
    const eq = body.indexOf("=");
    const name = eq === -1 ? body : body.slice(0, eq);

    if (!Object.hasOwn(known, name)) {
{{- if .Secrets}}
      const flags = Object.keys(known).map((flag) => ` + "`--${flag}`" + `).sort().join(", ");
      throw new UnknownFlagError(` + "`unknown flag, expected ${flags}. The flag is not shown because it may contain a secret`" + `);
{{- else}}
      throw new UnknownFlagError(` + "`checking flag ${JSON.stringify(name)}`" + `);
{{- end}}
    }

    if (eq !== -1) {
      {{if .Repeats}}(out[name] ??= []).push(body.slice(eq + 1)){{else}}out[name] = body.slice(eq + 1){{end}};
    } else if (known[name]) {
      {{if .Repeats}}(out[name] ??= []).push("true"){{else}}out[name] = "true"{{end}};
    } else if (i + 1 < args.length) {
      i += 1;
      {{if .Repeats}}(out[name] ??= []).push(args[i]!){{else}}out[name] = args[i]!{{end}};
    } else {
      throw new ConfigError(` + "`reading flag ${JSON.stringify(name)}: missing value`" + `);
    }
  }

  return out;
}
{{- if .Secrets}}

/** Parse a value and keep it out of the error message. */
function parseHidden<T>(name: string, kind: string, parse: () => T): T {
  try {
    return parse();
  } catch {
    throw new ConfigError(` + "`parsing ${name} hidden as ${kind}`" + `);
  }
}
{{- end}}
{{- if .Parsed}}

function parseFrom<T>(place: string, parse: () => T): T {
  try {
    return parse();
  } catch (error) {
    throw error instanceof ConfigError ? new ConfigError(` + "`${place}: ${error.message}`" + `) : error;
  }
}
{{- end}}
{{- if .Places}}

function placeOf(flags: Record<string, unknown>, flag: string, variable: string): string {
  return Object.hasOwn(flags, flag) ? ` + "`--${flag}`" + ` : variable;
}
{{- end}}
{{- if .Choices}}

function parseChoice<T extends string>(place: string, name: string, raw: string, values: readonly T[]): T {
  const lower = (text: string): string => text.replace(/[A-Z]/g, (letter) => letter.toLowerCase());
  const found = values.find((value) => lower(value) === lower(raw));
  if (found !== undefined) return found;

  throw new ConfigError(` + "`${place}: parsing ${name} {{if .Secrets}}hidden{{else}}${JSON.stringify(raw)}{{end}}: the values are ${values.join(\", \")}`" + `);
}
{{- end}}
{{- if .Repeats}}

function readEntries(name: string, flag: string, variable: string, flags: Record<string, string[]>): string[] | undefined {
  const words = Object.hasOwn(flags, flag) ? flags[flag] : undefined;
  const entries = words ?? process.env[variable]?.split(",");
  if (entries === undefined) return undefined;
  if (entries.length === 1 && entries[0] === "") return [];

  if (entries.includes("")) {
    const place = words === undefined ? "between two commas" : "of a repeated flag";
    throw new ConfigError(` + "`reading ${name} from ${placeOf(flags, flag, variable)}: parsing ${name} {{if .Secrets}}hidden as list{{else}}${JSON.stringify(entries.join(\",\"))}{{end}}: an entry ${place} is empty`" + `);
  }

  return entries;
}
{{- end}}
{{- if .Maps}}

function parseMap(place: string, name: string, entries: readonly string[]): Record<string, string> {
  const out = new Map<string, string>();

  for (const entry of entries) {
    const eq = entry.indexOf("=");
    const key = entry.slice(0, eq);
{{- if .Secrets}}
    if (eq === -1 || out.has(key)) {
      throw new ConfigError(` + "`reading ${name} from ${place}: parsing ${name} hidden as map`" + `);
    }
{{- else}}
    if (eq === -1) {
      throw new ConfigError(` + "`reading ${name} from ${place}: parsing ${name} ${JSON.stringify(entry)}: an entry is written as name=value`" + `);
    }
    if (out.has(key)) {
      throw new ConfigError(` + "`reading ${name} from ${place}: parsing ${name} ${JSON.stringify(entry)}: the name ${JSON.stringify(key)} appears twice`" + `);
    }
{{- end}}

    out.set(key, entry.slice(eq + 1));
  }

  return Object.fromEntries(out);
}
{{- end}}
{{- if .File}}{{template "file" .}}{{end}}
{{with .Binary}}
/** Config for {{.Name}}. */
export type {{pascal .Name}}Config = {
{{- range .Config}}
  /** {{comment .Doc}} */
  readonly {{camel .Name}}: {{fieldtype .}};
{{- end}}
};

/** Resolve config for {{.Name}} from flags then env then {{if $.File}}the config file then {{end}}defaults. */
export function load{{pascal .Name}}Config(args: readonly string[]): {{pascal .Name}}Config {
  const flags = parseFlags(args, {
{{- range .Config}}{{if .Flag}}
    {{quote .Flag}}: {{if eq (tstype .Type) "boolean"}}true{{else}}false{{end}},
{{- end}}{{end}}
  });
{{- if .Config}}
  const refused: ConfigError[] = [];
{{- end}}
{{range .Resolved}}
  const {{if .ConfigFile}}found{{else}}value{{end}}{{pascal .Name}} = gather(refused, () => {
{{- if .HoldsRecords}}
    let raw = file.{{camel .Name}}Entries;
{{- else if .Repeats}}
{{- if eq .Type "list"}}
    let raw = readEntries({{quote .Name}}, {{quote .Flag}}, {{quote .Env}}, flags);
{{- else}}
    const entries = readEntries({{quote .Name}}, {{quote .Flag}}, {{quote .Env}}, flags);
    let raw = entries && parseMap(placeOf(flags, {{quote .Flag}}, {{quote .Env}}), {{quote .Name}}, entries);
{{- end}}
{{- if .InFile}}
    raw ??= file.{{.Type}}s.get({{quote (entry .)}});
{{- end}}
{{- else}}
    let raw: string | undefined = undefined;
{{- if .Flag}}
    if (Object.hasOwn(flags, {{quote .Flag}})) raw = flags[{{quote .Flag}}]{{if $.Repeats}}?.at(-1){{end}};
{{- end}}
{{- if .Env}}
    if (raw === undefined) raw = process.env[{{quote .Env}}];
{{- end}}
{{- if .RefusesNothing}}
    if (raw === "") {
      throw new ConfigError(` + "`reading {{.Name}} from ${placeOf(flags, {{quote .Flag}}, {{quote .Env}})}: the value is empty`" + `);
    }
{{- end}}
{{- if .InFile}}
    if (raw === undefined) raw = file.texts.get({{quote (entry .)}});
{{- end}}
{{- if and .Secret .RequiredWhen}}
    if (raw === "" && {{holds .}}) {
      throw new ConfigError({{quote (printf "resolving %s: the secret is empty" .Waits)}});
    }
{{- end}}
{{- if .ConfigFile}}
    const named = raw !== undefined;
{{- end}}
{{- end}}
    if (raw === undefined) {
{{- if .Required}}
      throw new MissingRequiredError({{quote (printf "resolving %s: set it with %s" .Name (sources .))}});
{{- else}}
{{- if .RequiredWhen}}
      if ({{holds .}}) {
        throw new MissingRequiredError({{quote (printf "resolving %s: set it with %s" .Waits (sources .))}});
      }
{{- end}}
{{- if .Needs}}
      if ({{range $i, $name := .Needs}}{{if $i}} || {{end}}value{{pascal $name}} === undefined{{end}}) return undefined;
{{- end}}
      raw = {{if .HoldsRecords}}[]{{else}}{{default .}}{{end}};
{{- end}}
    }
{{- if and .Secret .Required}}
    if (raw === "") throw new ConfigError("resolving {{.Name}}: the secret is empty");
{{- end}}
{{- if .Secret}}
    if (raw !== "" && [...raw].length < {{.Shortest}}) {
      throw new ConfigError("resolving {{.Name}}: {{.TooShort}}");
    }
{{- end}}
{{if .ConfigFile}}
{{- if .Hidden}}
    const place = named ? ` + "`from ${placeOf(flags, {{quote .Flag}}, {{quote .Env}})}`" + ` : {{quote .Default}};
{{end}}
    return { path: raw, named{{if .Hidden}}, place{{end}} };
{{- else if eq .Type "enum"}}
    return parseChoice(
      ` + "`reading {{.Name}} from ${placeOf(flags, {{quote .Flag}}, {{quote .Env}})}`" + `, {{quote .Name}}, raw, [{{quoted .Values ", "}}] as const,
    );
{{- else if .IsParsed}}
    const text = raw;

    return parseFrom(` + "`reading {{.Name}} from ${placeOf(flags, {{quote .Flag}}, {{quote .Env}})}`" + `, () => {{if .Hidden}}parseHidden({{quote .Name}}, "{{.Type}}", () => {{template "parse" .}}){{else}}{{template "parse" .}}{{end}});
{{- else}}
    return raw;
{{- end}}
  });
{{- if .ConfigFile}}
  if (found{{pascal .Name}} === undefined) throw together(refused);

  const file = gather(refused, () => readConfigFile(found{{pascal .Name}}.path, found{{pascal .Name}}.named{{if .Hidden}}, found{{pascal .Name}}.place{{end}}));
  if (file === undefined) throw together(refused);

  const value{{pascal .Name}} = found{{pascal .Name}}.path;
{{- end}}
{{end}}
{{- if .Config}}
  if (
{{- range $i, $key := .Config}}{{if $i}} ||{{end}}
    value{{pascal .Name}} === undefined
{{- end}}
  ) {
    throw together(refused);
  }
{{end}}
  {{if $.Secrets}}const config: {{pascal .Name}}Config ={{else}}return{{end}} {
{{- range .Config}}
    {{camel .Name}}: value{{pascal .Name}},
{{- end}}
  };
{{- if $.Secrets}}

  const shown = (): unknown => JSON.parse({{camel .Name}}ConfigJson(config));

  return Object.defineProperties(config, {
    toJSON: { value: shown },
    [Symbol.for("nodejs.util.inspect.custom")]: { value: shown },
  });
{{- end}}
}

/** Render the resolved config in the canonical cross language form. */
export function {{camel .Name}}ConfigJson(c: {{pascal .Name}}Config): string {
  const ordered: Record<string, unknown> = {};
{{- range .Config}}
  ordered[{{quote .Name}}] = {{if .Secret}}"hidden"{{else}}c.{{camel .Name}}{{end}};
{{- end}}
{{- if $.Maps}}

  const shown = (value: unknown): string => {
    if (typeof value !== "object" || value === null || Array.isArray(value)) return JSON.stringify(value);

    const entries = Object.entries(value).sort(([a], [b]) => Buffer.compare(Buffer.from(a), Buffer.from(b)));

    return ` + "`{${entries.map(([name, text]) => `${JSON.stringify(name)}:${JSON.stringify(text)}`).join(\",\")}}`" + `;
  };
{{- end}}

  const keys = Object.keys(ordered).sort();
  const pairs = keys.map((k) => ` + "`${JSON.stringify(k)}:{{if $.Maps}}${shown(ordered[k])}{{else}}${JSON.stringify(ordered[k])}{{end}}`" + `);

  return ` + "`{${pairs.join(\",\")}}`" + `;
}
{{end}}
{{- define "parse"}}
{{- if eq (printf "%s" .Type) "duration"}}parseDurationMs(text)
{{- else if eq (tstype .Type) "number"}}parseInt10({{quote .Name}}, text)
{{- else}}parseBool(text)
{{- end}}
{{- end}}
{{- define "file"}}

type ConfigFile = {
  readonly texts: Map<string, string>;
  readonly lists: Map<string, string[]>;
  readonly maps: Map<string, Record<string, string>>;
{{- range .InFile}}{{if .HoldsRecords}}
  {{camel .Name}}Entries?: {{record .}}[];
{{- end}}{{end}}
};

function readConfigFile(path: string, named: boolean{{if .Secrets}}, place: string{{end}}): ConfigFile {
  const file: ConfigFile = { texts: new Map(), lists: new Map(), maps: new Map() };
  if (path === "") return file;

  const prefix = "reading config file " + {{if .Secrets}}place{{else}}JSON.stringify(path){{end}} + ": ";

  let body: Buffer;
  try {
    body = readFileSync(path);
  } catch (error) {
    const { code } = error as NodeJS.ErrnoException;
    if (code === "ENOENT" && !named) return file;

    throw new ConfigError(` + "`${prefix}${code === \"ENOENT\" ? \"No such file or directory\" : `the file cannot be read, ${code}`}`" + `);
  }

  let text: string;
  try {
    text = new TextDecoder("utf-8", { fatal: true }).decode(body);
  } catch {
    throw new ConfigError(` + "`${prefix}the file is not valid UTF-8`" + `);
  }

  const lines = new LineCounter();
  const document: Document = parseDocument(text, { schema: "failsafe", uniqueKeys: false, prettyErrors: false, lineCounter: lines });

  const where = (offset: number): string => {
    const { line, col } = lines.linePos(offset);

    return ` + "`line ${line} column ${col}: `" + `;
  };

  const at = (offset: number, cause: string): ConfigError =>
{{- if .Secrets}}
    new ConfigError(prefix + where(offset) + {{quote (printf "the text is not shown because the file may contain %s" (names .Secrets))}});
{{- else}}
    new ConfigError(prefix + where(offset) + cause);
{{- end}}

  const [wrong] = document.errors;
  if (wrong !== undefined) throw at(wrong.pos[0], wrong.message);

  const control = text.search(/[^\t\n\r\x20-\x7e\x85\xa0-\ud7ff\ue000-\ufffd\u{10000}-\u{10ffff}]/u);
  if (control !== -1) throw at(control, "the file holds a control character");

  if (document.contents === null) return file;

  const offsetOf = (node: Node): number => node.range?.[0] ?? 0;

  const heldBy = (node: Node): Node => {
    const held = isAlias(node) ? node.resolve(document) : node;
    if (held === undefined) throw at(offsetOf(node), "the alias names an unknown anchor");

    return held;
  };

  const textOf = (node: Node): string => {
    const held = heldBy(node);
    if (!isScalar(held)) throw at(offsetOf(node), "a text belongs here");
    if (![undefined, "!", "tag:yaml.org,2002:str"].includes(held.tag)) throw at(offsetOf(node), "the loader reads no YAML tag");

    const value = String(held.value);
    if (held.type !== "PLAIN" || held.tag !== undefined) return value;
    if (["", "~", "null", "Null", "NULL"].includes(value)) throw at(offsetOf(node), "the value is missing");

    return value;
  };
{{- $strings := false}}{{range .InFile}}{{if .HoldsStrings}}{{$strings = true}}{{end}}{{end}}
{{- if $strings}}

  const stringOf = (node: Node): string => {
    const [held, value] = [heldBy(node), textOf(node)];
    if (isScalar(held) && held.type === "PLAIN" && held.tag === undefined && /^(` + numberOrBoolean + `)$/.test(value)) {
      throw at(offsetOf(node), ` + "`expected a string but found ${value}, add quotes: \"${value}\"`" + `);
    }

    return value;
  };
{{- end}}

  const entriesOf = (node: Node): Map<string, [Node, Node]> => {
    const held = heldBy(node);
    if (!isMap<Node, Node | null>(held)) throw at(offsetOf(node), "a map belongs here");

    const found = new Map<string, [Node, Node]>();
    for (const { key, value } of held.items) {
      const name = textOf(key);
      if (isScalar(key) && key.type === "PLAIN" && key.tag === undefined && name === "<<") {
        throw at(offsetOf(key), "the loader reads no merge key");
      }
      if (found.has(name)) throw at(offsetOf(key), ` + "`the name ${JSON.stringify(name)} appears twice`" + `);
      if (value === null) throw at(offsetOf(key), "the value is missing");

      found.set(name, [key, value]);
    }

    return found;
  };
{{- if .Lists}}

  const listOf = (node: Node): string[] => {
    const held = heldBy(node);
    if (!isSeq<Node>(held)) throw at(offsetOf(node), "a list belongs here");

    return held.items.map(stringOf);
  };
{{- end}}
{{- if .Records}}

  const recordsOf = <T>(node: Node, fields: readonly string[], optional: readonly string[]): T[] => {
    const held = heldBy(node);
    if (!isSeq<Node>(held)) throw at(offsetOf(node), "a list belongs here");

    return held.items.map((entry) => {
      const found = entriesOf(entry);
      for (const [name, [key]] of found) {
        if (!fields.includes(name)) {
          throw at(offsetOf(key), ` + "`unknown entry ${JSON.stringify(name)}, the entries are ${fields.join(\", \")}`" + `);
        }
      }

      const missing = fields.find((field) => !found.has(field) && !optional.includes(field));
      if (missing !== undefined) throw at(offsetOf(entry), ` + "`the entry ${JSON.stringify(missing)} is missing`" + `);

      const written = fields.flatMap((field) => {
        const pair = found.get(field);

        return pair === undefined ? [] : [[field, stringOf(pair[1])]];
      });

      return Object.fromEntries(written) as T;
    });
  };
{{- end}}

  for (const [name, [key, value]] of entriesOf(document.contents)) {
    switch (name) {
{{- range .Outside}}
      case {{quote (entry .)}}:
        throw new ConfigError(prefix + {{quote (printf "entry \"%s\": the path of this file depends on it, set it with %s" (entry .) (sources .))}});
{{- end}}
{{- range .InFile}}
      case {{quote (entry .)}}:
{{- if eq .Type "list"}}
        file.lists.set(name, listOf(value));
{{- else if eq .Type "map"}}
        file.maps.set(name, Object.fromEntries([...entriesOf(value).values()].map(([entry, held]) => [stringOf(entry), stringOf(held)])));
{{- else if .HoldsRecords}}
        file.{{camel .Name}}Entries = recordsOf(value, [{{quoted .Fields ", "}}], [{{quoted .OptionalFields ", "}}]);
{{- else}}
        file.texts.set(name, {{if .IsString}}string{{else}}text{{end}}Of(value));
{{- end}}
        break;
{{- end}}
      default:
{{- if .Secrets}}
        throw new ConfigError(prefix + where(offsetOf(key)) + {{quote (printf "unknown entry, expected %s. The entry is not shown because the file may contain %s" (names .InFile) (names .Secrets))}});
{{- else}}
        throw at(offsetOf(key), ` + "`unknown entry ${JSON.stringify(name)}, expected {{names .InFile}}`" + `);
{{- end}}
    }
  }
{{- $check := false}}
{{- range .InFile}}{{if and (not .Repeats) (or .Filled .Secret (eq .Type "enum") (parser .))}}{{$check = true}}{{end}}{{end}}
{{- if $check}}

  const check = (entry: string, refuse: (raw: string) => string | undefined): void => {
    const raw = file.texts.get(entry);
    const cause = raw === undefined ? undefined : refuse(raw);
    if (cause !== undefined) throw new ConfigError(` + "`${prefix}entry \"${entry}\": ${cause}`" + `);
  };
{{range .InFile}}
{{- if .Filled}}
  check({{quote (entry .)}}, (raw) => (raw === "" ? "the value is empty" : undefined));
{{- end}}
{{- if .Secret}}
  check({{quote (entry .)}}, (raw) => (raw !== "" && [...raw].length < {{.Shortest}} ? {{quote .TooShort}} : undefined));
{{- end}}
{{- if eq .Type "enum"}}
  check({{quote (entry .)}}, (raw) => {
    parseChoice(` + "`${prefix}entry \"{{entry .}}\"`" + `, {{quote .Name}}, raw, [{{quoted .Values ", "}}]);

    return undefined;
  });
{{- else if parser .}}
  check({{quote (entry .)}}, (raw) => {
    try {
      {{parser .}};

      return undefined;
    } catch {
      return {{if .Hidden}}"parsing {{.Name}} hidden as {{.Type}}"{{else if eq .Type "int"}}` + "`parsing ${JSON.stringify(raw)} as int`" + `{{else}}` + "`parsing {{.Type}} ${JSON.stringify(raw)}`" + `{{end}};
    }
  });
{{- end}}
{{- end}}
{{- end}}

  return file;
}
{{- end}}`))
