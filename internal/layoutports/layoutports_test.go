package layoutports

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func layoutHolding(t *testing.T, ports string) map[string]interface{} {
	t.Helper()

	var layout map[string]interface{}
	if err := json.Unmarshal([]byte(`{"ports": `+ports+`}`), &layout); err != nil {
		t.Fatalf("reading the fixture: %v", err)
	}

	return layout
}

func TestAnEntryKeepsItsNameItsKindItsAdaptersAndEveryOtherKey(t *testing.T) {
	specs, err := Read(layoutHolding(t, `["OrderStore", {"name": "Dice", "kind": "rollDice", "adapters": ["loaded"], "loaded": {"face": 4}}]`))
	if err != nil {
		t.Fatalf("reading the ports: %v", err)
	}

	want := []Spec{
		{Name: "OrderStore"},
		{Name: "Dice", Kind: "rollDice", Adapters: &[]string{"loaded"}, Keys: map[string]interface{}{"loaded": map[string]interface{}{"face": float64(4)}}},
	}

	if !reflect.DeepEqual(specs, want) {
		t.Fatalf("the ports are %+v, want %+v", specs, want)
	}

	if !specs[0].NamesAForeignPort() || specs[1].NamesAForeignPort() {
		t.Fatal("a bare name is a port of another cell and a declaration is not")
	}
}

func TestALayoutWithNoPortsHoldsNoPort(t *testing.T) {
	specs, err := Read(map[string]interface{}{"cell": "udp"})
	if err != nil || specs != nil {
		t.Fatalf("the ports are %+v and the error is %v, want neither", specs, err)
	}
}

func TestAPortEntryThatBreaksTheListFormIsRefusedByName(t *testing.T) {
	for _, tc := range []struct{ name, ports, want string }{
		{"a map in place of the list", `{"Dice": {"adapters": ["loaded"]}}`, "it is a list whose entries are a port name or an object naming the port"},
		{"a number in place of a name", `[7]`, "entry 0: it is a port name or an object naming the port, not 7"},
		{"an empty name", `[""]`, "entry 0: it is a port name or an object naming the port"},
		{"an object with no name", `["OrderStore", {"kind": "rollDice"}]`, "entry 1: it names no port, name is a string"},
		{"a kind that is no string", `[{"name": "Dice", "kind": 6}]`, `port "Dice" names its kind as 6, a kind is a string`},
		{"an empty kind", `[{"name": "Dice", "kind": ""}]`, "a kind is a string"},
		{"adapters that are no list", `[{"name": "Dice", "adapters": "loaded"}]`, `port "Dice": its adapters is a list of adapter kinds, not loaded`},
		{"an adapter that is no string", `[{"name": "Dice", "adapters": [6]}]`, `port "Dice": an adapters entry is an adapter kind, not 6`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Read(layoutHolding(t, tc.ports))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want a refusal carrying %q, got %v", tc.want, err)
			}
		})
	}
}
