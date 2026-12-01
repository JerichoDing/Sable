package messagelink

import (
	"strings"
	"testing"

	"sable/internal/appenv"
)

func TestRoundTripAcrossEnvironmentsAndScopes(t *testing.T) {
	for _, env := range []appenv.Env{appenv.Dev, appenv.Test, appenv.Production} {
		for _, scoped := range []bool{false, true} {
			loc := Location{ProjectRoot: "/Users/me/项目 & 工作", SessionID: "session+1", EntryID: "entry-1"}
			if scoped {
				loc.TeamID, loc.ContextID = "team one", "context/1"
			}
			link, err := Encode(env, loc)
			if err != nil {
				t.Fatal(err)
			}
			got, err := Parse(env, link)
			if err != nil || got != loc {
				t.Fatalf("round trip: %+v %v", got, err)
			}
			other := appenv.Production
			if env == other {
				other = appenv.Test
			}
			if _, err := Parse(other, link); err == nil {
				t.Fatalf("cross-environment link accepted: %s", link)
			}
		}
	}
}

func TestRejectMalformedAndAmbiguousLinks(t *testing.T) {
	base := "sable-test://message?project=%2Ftmp&session=s&entry=e"
	for _, raw := range []string{
		base + "&entry=other", base + "&extra=x", base + "&team=t", base + "&team=&context=", base + "#fragment",
		"sable-test://user@message?project=%2Ftmp&session=s&entry=e",
		"sable-test://message/path?project=%2Ftmp&session=s&entry=e",
		"sable-test://message?project=relative&session=s&entry=e",
		"sable-test://message?project=%2Ftmp%2F..%2Fbad&session=s&entry=e",
		"sable-test://message?project=%2Ftmp&session=s&entry=%00",
		"sable-test://message?project=%2Ftmp&session=s&entry=%ff",
		"sable-test://message?project=%2Ftmp&session=s&entry=%zz",
		base + strings.Repeat("x", 8193),
	} {
		if _, err := Parse(appenv.Test, raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
}
