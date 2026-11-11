package module

import (
	"reflect"
	"strings"
	"testing"
)

// panics is the value f panics with, nil when it doesn't.
func panics(f func()) (v any) {
	defer func() { v = recover() }()
	f()
	return nil
}

func TestRegisterStopsABadOrRepeatedName(t *testing.T) {
	for _, name := range []string{"", "Pdf", "1pdf", "-pdf", "pdf_export", "pdf export", "pdf/x"} {
		v := panics(func() { Register(Module{Name: name}) })
		if s, _ := v.(string); !strings.Contains(s, "bad name") {
			t.Errorf("%q: panic %v, want a bad name", name, v)
		}
	}
	Register(Module{Name: "reg-twice"})
	v := panics(func() { Register(Module{Name: "reg-twice"}) })
	if s, _ := v.(string); !strings.Contains(s, `"reg-twice" registered twice`) {
		t.Errorf("repeated: panic %v", v)
	}
}

func TestAllAndOn(t *testing.T) {
	Register(Module{Name: "on-b"})
	Register(Module{Name: "on-a"})
	var names []string
	for _, m := range All() {
		if strings.HasPrefix(m.Name, "on-") {
			names = append(names, m.Name)
		}
	}
	if !reflect.DeepEqual(names, []string{"on-a", "on-b"}) {
		t.Errorf("All: %v, want them by name", names)
	}

	on, missing := On([]string{"on-b", "gone", "on-a", "on-b", "gone"})
	if !reflect.DeepEqual(on, []string{"on-b", "on-a"}) || !reflect.DeepEqual(missing, []string{"gone"}) {
		t.Errorf("On: %v, %v", on, missing)
	}
	if on, missing := On(nil); on != nil || missing != nil {
		t.Errorf("On(nil): %v, %v", on, missing)
	}
}
