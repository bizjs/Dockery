package scope

import (
	"reflect"
	"testing"
)

func TestParse(t *testing.T) {
	cases := []struct {
		in      string
		want    Scope
		wantErr bool
	}{
		{"repository:alice/app:pull,push", Scope{TypeRepository, "alice/app", []string{"pull", "push"}}, false},
		{"repository:alice/app:*", Scope{TypeRepository, "alice/app", []string{"*"}}, false},
		{"registry:catalog:*", Scope{TypeRegistry, "catalog", []string{"*"}}, false},
		{"  repository : alice/app : pull , push  ",
			Scope{TypeRepository, "alice/app", []string{"pull", "push"}}, false},
		{"repository:alice/app:", Scope{TypeRepository, "alice/app", nil}, false},
		// Malformed
		{"", Scope{}, true},
		{"repository", Scope{}, true},
		{"repository:alice/app", Scope{}, true},
		{":alice/app:pull", Scope{}, true},
		{"repository::pull", Scope{}, true},
	}
	for _, c := range cases {
		got, err := Parse(c.in)
		if (err != nil) != c.wantErr {
			t.Errorf("Parse(%q) err=%v, wantErr=%v", c.in, err, c.wantErr)
			continue
		}
		if err == nil && !reflect.DeepEqual(got, c.want) {
			t.Errorf("Parse(%q) = %+v, want %+v", c.in, got, c.want)
		}
	}
}
