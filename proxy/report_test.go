package proxy

import (
	"strings"
	"testing"
)

func TestValidVersion(t *testing.T) {
	for v, want := range map[string]bool{
		"1.0.0": true, "1.0.0-beta.1": true, strings.Repeat("1", 64): true,
		"": false, strings.Repeat("1", 65): false, "../../evil/x": false, "1.0/x": false, "1%2f": false, "-1": false, "1.0\n": false, "1 0": false,
	} {
		if ValidVersion(v) != want {
			t.Errorf("%q 是否合法应为 %v", v, want)
		}
	}
}
