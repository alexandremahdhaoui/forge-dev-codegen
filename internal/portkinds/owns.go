package portkinds

import (
	"fmt"
	"regexp"
	"slices"
)

var fullPathRe = regexp.MustCompile(`^[a-z_][a-z0-9_]*(::[A-Za-z_][A-Za-z0-9_]*)+!?$`)

func CheckOwns(names []string) error {
	for i, name := range names {
		if !fullPathRe.MatchString(name) {
			return fmt.Errorf("owns names %q, a name is a full path such as std::fs::write", name)
		}

		if slices.Contains(names[:i], name) {
			return fmt.Errorf("owns names %q twice", name)
		}
	}

	return nil
}

func (t Table) Owners(language string) map[string][]string {
	owners := map[string][]string{}

	for _, kind := range t.Names() {
		for _, name := range t.kinds[kind].languages[language].Owns {
			owners[name] = append(owners[name], kind)
		}
	}

	return owners
}
