package myvariant

import (
	"strings"
	"testing"

	"github.com/tamnd/any-cli/kit"
)

// These tests are offline: they exercise the URI driver's pure string functions
// and the host wiring (mint, resolve), which need no network. The client's
// HTTP behaviour is covered in myvariant_test.go.

func TestDomainInfo(t *testing.T) {
	info := Domain{}.Info()
	if info.Scheme != "myvariant" {
		t.Errorf("Scheme = %q, want myvariant", info.Scheme)
	}
	if len(info.Hosts) == 0 || info.Hosts[0] != Host {
		t.Errorf("Hosts = %v, want [%s]", info.Hosts, Host)
	}
	if info.Identity.Binary != "myvariant" {
		t.Errorf("Identity.Binary = %q, want myvariant", info.Identity.Binary)
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		in  string
		typ string
		id  string
	}{
		{"rs328", "variant", "rs328"},
		{"chr8:g.19819724C>G", "variant", "chr8:g.19819724C>G"},
		{"BRCA1", "variant", "BRCA1"},
	}
	for _, tc := range cases {
		typ, id, err := Domain{}.Classify(tc.in)
		if err != nil || typ != tc.typ || id != tc.id {
			t.Errorf("Classify(%q) = (%q, %q, %v), want (%q, %q, nil)",
				tc.in, typ, id, err, tc.typ, tc.id)
		}
	}
}

func TestClassifyEmpty(t *testing.T) {
	_, _, err := Domain{}.Classify("")
	if err == nil {
		t.Error("Classify(\"\") should return error")
	}
}

func TestLocate(t *testing.T) {
	t.Run("rsid", func(t *testing.T) {
		got, err := Domain{}.Locate("variant", "rs328")
		want := "https://www.ncbi.nlm.nih.gov/snp/rs328"
		if err != nil || got != want {
			t.Errorf("Locate = (%q, %v), want (%q, nil)", got, err, want)
		}
	})

	t.Run("hgvs", func(t *testing.T) {
		got, err := Domain{}.Locate("variant", "chr8:g.19819724C>G")
		want := "https://myvariant.info/variant/chr8:g.19819724C>G"
		if err != nil || got != want {
			t.Errorf("Locate = (%q, %v), want (%q, nil)", got, err, want)
		}
	})

	t.Run("unknown type", func(t *testing.T) {
		_, err := Domain{}.Locate("page", "foo")
		if err == nil {
			t.Error("Locate with unknown type should error")
		}
	})
}

func TestNormalizeRsID(t *testing.T) {
	cases := []struct{ in, want string }{
		{"rs328", "rs328"},
		{"328", "rs328"},
		{"  rs12345  ", "rs12345"},
		{"  67890  ", "rs67890"},
	}
	for _, tc := range cases {
		got := normalizeRsID(tc.in)
		if got != tc.want {
			t.Errorf("normalizeRsID(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestHostWiring(t *testing.T) {
	h, err := kit.Open()
	if err != nil {
		t.Fatal(err)
	}

	v := &Variant{ID: "rs328", RsID: "rs328", Gene: "LPL"}
	u, err := h.Mint(v)
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	if !strings.HasPrefix(u.String(), "myvariant://variant/") {
		t.Errorf("Mint = %q, want myvariant://variant/... prefix", u.String())
	}

	got, err := h.ResolveOn("myvariant", "rs328")
	if err != nil {
		t.Fatalf("ResolveOn: %v", err)
	}
	if got.String() != "myvariant://variant/rs328" {
		t.Errorf("ResolveOn = %q, want myvariant://variant/rs328", got.String())
	}
}
