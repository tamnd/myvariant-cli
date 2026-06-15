package myvariant

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSearchVariants(t *testing.T) {
	resp := wireSearchResp{
		Total: 2,
		Hits: []wireVariant{
			{
				ID:    "chr8:g.19819724C>G",
				Score: 5.23,
				DBSnp: &struct {
					Rsid string `json:"rsid"`
				}{Rsid: "rs328"},
				CADD: &struct {
					Phred float64 `json:"phred"`
				}{Phred: 18.5},
				ClinVar: &struct {
					VariantID int `json:"variant_id"`
					RCV       *struct {
						ClinSig string `json:"clinical_significance"`
					} `json:"rcv"`
				}{
					VariantID: 12345,
					RCV: &struct {
						ClinSig string `json:"clinical_significance"`
					}{ClinSig: "Benign"},
				},
			},
		},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/query" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		if q := r.URL.Query().Get("q"); q != "rs328" {
			t.Errorf("q = %q, want rs328", q)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	c := NewClient()
	c.BaseURL = srv.URL
	c.Rate = 0

	variants, total, err := c.SearchVariants(context.Background(), "rs328", 5, "")
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 {
		t.Errorf("total = %d, want 2", total)
	}
	if len(variants) != 1 {
		t.Fatalf("len(variants) = %d, want 1", len(variants))
	}
	v := variants[0]
	if v.ID != "chr8:g.19819724C>G" {
		t.Errorf("ID = %q, want chr8:g.19819724C>G", v.ID)
	}
	if v.RsID != "rs328" {
		t.Errorf("RsID = %q, want rs328", v.RsID)
	}
	if v.CADD != 18.5 {
		t.Errorf("CADD = %v, want 18.5", v.CADD)
	}
	if v.ClinSig != "Benign" {
		t.Errorf("ClinSig = %q, want Benign", v.ClinSig)
	}
	if v.ClinVarID != 12345 {
		t.Errorf("ClinVarID = %d, want 12345", v.ClinVarID)
	}
}

func TestSearchVariantsAssembly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asm := r.URL.Query().Get("assembly"); asm != "hg19" {
			t.Errorf("assembly = %q, want hg19", asm)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(wireSearchResp{Total: 0, Hits: []wireVariant{}})
	}))
	defer srv.Close()

	c := NewClient()
	c.BaseURL = srv.URL
	c.Rate = 0

	_, _, err := c.SearchVariants(context.Background(), "BRCA1", 5, "hg19")
	if err != nil {
		t.Fatal(err)
	}
}

func TestGetVariant(t *testing.T) {
	wv := wireVariant{
		ID: "chr8:g.19819724C>G",
		GnomadExome: &struct {
			AF struct {
				AF float64 `json:"af"`
			} `json:"af"`
		}{AF: struct {
			AF float64 `json:"af"`
		}{AF: 0.0035}},
		DbNSFP: &struct {
			GeneName string `json:"genename"`
		}{GeneName: "LPL"},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// path should be /variant/<encoded id>
		if r.URL.Path == "" {
			t.Error("empty path")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(wv)
	}))
	defer srv.Close()

	c := NewClient()
	c.BaseURL = srv.URL
	c.Rate = 0

	v, err := c.GetVariant(context.Background(), "chr8:g.19819724C>G", "")
	if err != nil {
		t.Fatal(err)
	}
	if v.ID != "chr8:g.19819724C>G" {
		t.Errorf("ID = %q, want chr8:g.19819724C>G", v.ID)
	}
	if v.GnomadAF != 0.0035 {
		t.Errorf("GnomadAF = %v, want 0.0035", v.GnomadAF)
	}
	if v.Gene != "LPL" {
		t.Errorf("Gene = %q, want LPL", v.Gene)
	}
}

func TestGetVariantNilFields(t *testing.T) {
	// All optional nested fields are nil — should not panic.
	wv := wireVariant{ID: "chr1:g.100A>T"}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(wv)
	}))
	defer srv.Close()

	c := NewClient()
	c.BaseURL = srv.URL
	c.Rate = 0

	v, err := c.GetVariant(context.Background(), "chr1:g.100A>T", "")
	if err != nil {
		t.Fatal(err)
	}
	if v.ID != "chr1:g.100A>T" {
		t.Errorf("ID = %q, want chr1:g.100A>T", v.ID)
	}
	if v.RsID != "" || v.ClinSig != "" || v.Gene != "" {
		t.Errorf("optional fields should be empty, got rsid=%q clinSig=%q gene=%q", v.RsID, v.ClinSig, v.Gene)
	}
}

func TestRetryOn503(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(wireSearchResp{Total: 0, Hits: []wireVariant{}})
	}))
	defer srv.Close()

	c := NewClient()
	c.BaseURL = srv.URL
	c.Rate = 0
	c.Retries = 5

	start := time.Now()
	_, _, err := c.SearchVariants(context.Background(), "test", 1, "")
	if err != nil {
		t.Fatal(err)
	}
	if hits != 3 {
		t.Errorf("server saw %d hits, want 3", hits)
	}
	if time.Since(start) < 500*time.Millisecond {
		t.Error("retries did not back off")
	}
}

func TestGetUserAgent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("request carried no User-Agent")
		}
		_, _ = w.Write([]byte(`{"total":0,"hits":[]}`))
	}))
	defer srv.Close()

	c := NewClient()
	c.BaseURL = srv.URL
	c.Rate = 0

	_, _, err := c.SearchVariants(context.Background(), "test", 1, "")
	if err != nil {
		t.Fatal(err)
	}
}
