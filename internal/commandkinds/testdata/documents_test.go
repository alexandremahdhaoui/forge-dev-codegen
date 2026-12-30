package cases_test

import (
	"context"
	"fmt"
	"maps"
	"math"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"example.org/cases/readtypeddocuments/internal/adapter/runadapter"
	"example.org/cases/readtypeddocuments/internal/types/runtypes"
	"example.org/cases/readtypeddocuments/internal/types/sampletypes"
)

const profile = "kind: Profile\nmetadata:\n  name: laptop\nrefs: []\n"

var typesWithChoices = []reflect.Type{reflect.TypeFor[sampletypes.Resource](), reflect.TypeFor[sampletypes.ResolverSpec]()}

func shownDocuments(documents []runtypes.TypedDocument[sampletypes.Resource]) string {
	lines := []string{}
	for _, document := range documents {
		lines = append(lines, document.Path+" "+shown(reflect.ValueOf(document.Document)))
	}

	return strings.Join(lines, "\n")
}

func shown(value reflect.Value) string {
	switch value.Kind() {
	case reflect.Pointer:
		if value.IsNil() {
			return "None"
		}

		return "Some(" + shown(value.Elem()) + ")"
	case reflect.String:
		return strconv.Quote(value.String())
	case reflect.Float64:
		return shownNumber(value.Float())
	case reflect.Slice:
		entries := []string{}
		for i := range value.Len() {
			entries = append(entries, shown(value.Index(i)))
		}

		return "[" + strings.Join(entries, ", ") + "]"
	case reflect.Map:
		held := value.Interface().(map[string]string)
		entries := []string{}

		for _, name := range slices.Sorted(maps.Keys(held)) {
			entries = append(entries, strconv.Quote(name)+": "+strconv.Quote(held[name]))
		}

		return "{" + strings.Join(entries, ", ") + "}"
	case reflect.Struct:
		return shownFields(value)
	default:
		return fmt.Sprint(value.Interface())
	}
}

func shownNumber(number float64) string {
	switch {
	case math.IsInf(number, 0):
		return strings.TrimPrefix(strings.ToLower(fmt.Sprint(number)), "+")
	case math.Abs(number) < 1e16:
		return strconv.FormatFloat(number, 'f', 1, 64)
	default:
		return strings.Replace(strconv.FormatFloat(number, 'e', -1, 64), "e+", "e", 1)
	}
}

func shownFields(value reflect.Value) string {
	fields := []string{}

	for i := range value.NumField() {
		name, field := value.Type().Field(i).Name, value.Field(i)

		switch hasChoices := slices.Contains(typesWithChoices, value.Type()); {
		case hasChoices && !field.IsNil():
			fields = append(fields, name+"("+shown(field.Elem())+")")
		case !hasChoices:
			fields = append(fields, strings.ReplaceAll(strings.ToLower(name), "ispublic", "is_public")+": "+shown(field))
		}
	}

	if slices.Contains(typesWithChoices, value.Type()) {
		return strings.Join(fields, " and ")
	}

	return value.Type().Name() + " { " + strings.Join(fields, ", ") + " }"
}

func readsOf(s sandbox) runadapter.SampleReads {
	return runadapter.NewSampleReads(runtypes.SampleSettings{Directory: s.path("directory")})
}

func read(s sandbox) ([]runtypes.TypedDocument[sampletypes.Resource], error) {
	return readsOf(s).ReadTypedDocumentsInDirectory(context.Background(), runtypes.ReadTypedDocuments{})
}

func (s sandbox) write(name, content string) {
	s.t.Helper()

	if err := os.WriteFile(s.path(name), []byte(content), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

func (s sandbox) writeAThousandFiles() {
	s.t.Helper()
	s.run("mkdir directory")

	for number := range 1000 {
		s.write(fmt.Sprintf("directory/%04d.yaml", number), strings.ReplaceAll(profile, "laptop", fmt.Sprintf("laptop-%d", number)))
	}
}

func TestAThousandFilesArriveInTheOrderOfTheirPaths(t *testing.T) {
	s := newSandbox(t)
	s.writeAThousandFiles()

	documents, err := read(s)
	if err != nil || len(documents) != 1000 {
		t.Fatalf("%d documents arrive with the error %v", len(documents), err)
	}

	for number, document := range documents {
		if document.Path != fmt.Sprintf("%04d.yaml", number) || document.Document.Profile.Metadata.Name != fmt.Sprintf("laptop-%d", number) {
			t.Fatalf("the document %d is %+v", number, document)
		}
	}
}

func TestFilesThatAreNotOnTheDiskGiveTheSameDocumentsAsTheDirectory(t *testing.T) {
	s := newSandbox(t)
	s.run("mkdir -p directory/deep")

	files := []runtypes.NamedFile{}
	for _, name := range []string{"deep-one.yaml", "deep/two.yml", "a.yaml", "deep/notes.txt"} {
		s.write("directory/"+name, profile)
		files = append(files, runtypes.NamedFile{Path: name, Mode: 0o644, Content: []byte(profile)})
	}

	onTheDisk, err := read(s)
	if err != nil {
		t.Fatal(err)
	}

	documents, err := readsOf(s).ReadTypedDocumentsOf(context.Background(), files)
	if err != nil || !reflect.DeepEqual(documents, onTheDisk) {
		t.Fatalf("the documents are %+v with the error %v, want %+v", documents, err, onTheDisk)
	}

	paths := []string{}
	for _, document := range documents {
		paths = append(paths, document.Path)
	}

	if want := []string{"a.yaml", "deep/two.yml", "deep-one.yaml"}; !slices.Equal(paths, want) {
		t.Fatalf("the paths are %q, want %q", paths, want)
	}

	if documents, err := readsOf(s).ReadTypedDocumentsOf(context.Background(), nil); err != nil || len(documents) != 0 {
		t.Fatalf("no file gives %+v with the error %v", documents, err)
	}
}

func TestARefusalOfFilesThatAreNotOnTheDiskNamesTheirOwnPaths(t *testing.T) {
	for want, files := range map[string][]runtypes.NamedFile{
		"invalid resource files:\nprivate/b.yaml:1:7: the text is not written in UTF-8, save the file in UTF-8\nprivate/resources/git.yaml:1:7: unknown kind \"Profil\"": {
			{Path: "private/resources/git.yaml", Content: []byte("kind: Profil\n")},
			{Path: "private/b.yaml", Content: []byte("kind: \xff\n")},
		},
		"invalid resource files:\nprivate/web.yaml:4:7: the value": {
			{Path: "private/web.yaml", Content: []byte("kind: Server\nmetadata:\n  name: web\nport: 9223372036854775808\n")},
		},
	} {
		if _, err := readsOf(newSandbox(t)).ReadTypedDocumentsOf(context.Background(), files); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("the refusal is %v, want %s", err, want)
		}
	}
}

func TestEachDocumentOfAFileBringsTheCompleteTextOfTheFile(t *testing.T) {
	s := newSandbox(t)
	s.run("mkdir directory")

	text := "# at home\n" + profile + "---\n" + strings.ReplaceAll(profile, "laptop", "phone")
	s.write("directory/devices.yaml", text)

	documents, err := read(s)
	if err != nil || len(documents) != 2 || documents[0].Text != text || documents[1].Text != text {
		t.Fatalf("the documents are %+v with the error %v", documents, err)
	}
}

func TestEveryWrongFileOfAThousandIsNamedInOneRefusal(t *testing.T) {
	s := newSandbox(t)
	s.writeAThousandFiles()

	for _, number := range []string{"0007", "0990"} {
		s.write("directory/"+number+".yaml", strings.ReplaceAll(profile, "laptop", "8080"))
	}

	const message = `expected a string but found 8080, add quotes: "8080"`

	want := "invalid resource files:\nSANDBOX/directory/0007.yaml:3:9: " + message + "\nSANDBOX/directory/0990.yaml:3:9: " + message
	if _, err := read(s); err == nil || s.hidden(err.Error()) != want {
		t.Fatalf("the refusal is %v, want %s", err, want)
	}
}
