package strictjson

import "testing"

func TestScanValidNested(t *testing.T) {
	raw := []byte(`{"a":1,"b":{"c":[1,{"d":true,"e":null}],"f":"x"},"g":[]}`)
	if err := Scan(raw); err != nil {
		t.Fatalf("valid nested object rejected: %v", err)
	}
}

func TestScanDuplicateKeys(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		key  string
	}{
		{"top level", `{"a":1,"a":2}`, "a"},
		{"nested object", `{"a":{"b":1,"b":2}}`, "b"},
		{"inside array", `{"list":[{"b":1,"b":2}]}`, "b"},
	}
	for _, c := range cases {
		err := Scan([]byte(c.raw))
		if err == nil || err.Kind != KindDuplicate || err.Key != c.key {
			t.Fatalf("%s: want duplicate %q, got %v", c.name, c.key, err)
		}
	}
}

func TestScanStructural(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want Kind
	}{
		{"array top", "[1]", KindNotObject},
		{"scalar top", "5", KindNotObject},
		{"trailing garbage", `{} x`, KindTrailing},
		{"second object", `{}{}`, KindTrailing},
		{"truncated", `{"a":`, KindMalformed},
		{"unclosed array", `{"a":[1`, KindMalformed},
	}
	for _, c := range cases {
		err := Scan([]byte(c.raw))
		if err == nil || err.Kind != c.want {
			t.Fatalf("%s: want %v, got %v", c.name, c.want, err)
		}
	}
}
