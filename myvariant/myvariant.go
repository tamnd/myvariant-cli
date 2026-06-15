// Package myvariant is the library behind the myvariant command line:
// the HTTP client, request shaping, and the typed data models for MyVariant.info.
//
// The Client here is the spine every command shares. It sets a real
// User-Agent, paces requests so a busy session stays polite, and retries the
// transient failures (429 and 5xx) that any public API throws under load.
package myvariant

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultUserAgent identifies the client to MyVariant.info.
const DefaultUserAgent = "myvariant-cli/0.1.0 (+https://github.com/tamnd/myvariant-cli)"

// Host is the site this client talks to, and the host the URI driver in
// domain.go claims.
const Host = "myvariant.info"

// baseURL is the root every request is built from.
const baseURL = "https://myvariant.info/v1"

// defaultFields is the set of fields requested for every variant query.
const defaultFields = "dbsnp.rsid,clinvar.variant_id,clinvar.rcv.clinical_significance,cadd.phred,gnomad_exome.af.af,dbnsfp.genename"

// --- wire types ---

type wireVariant struct {
	ID    string  `json:"_id"`
	Score float64 `json:"_score"`
	DBSnp *struct {
		Rsid string `json:"rsid"`
	} `json:"dbsnp"`
	ClinVar *struct {
		VariantID int `json:"variant_id"`
		RCV       *struct {
			ClinSig string `json:"clinical_significance"`
		} `json:"rcv"`
	} `json:"clinvar"`
	CADD *struct {
		Phred float64 `json:"phred"`
	} `json:"cadd"`
	GnomadExome *struct {
		AF struct {
			AF float64 `json:"af"`
		} `json:"af"`
	} `json:"gnomad_exome"`
	DbNSFP *struct {
		GeneName string `json:"genename"`
	} `json:"dbnsfp"`
}

type wireSearchResp struct {
	Total int           `json:"total"`
	Hits  []wireVariant `json:"hits"`
}

// --- public types ---

// Variant is a single annotated genetic variant from MyVariant.info.
type Variant struct {
	ID        string  `json:"id"                             kit:"id"`
	RsID      string  `json:"rsid,omitempty"`
	ClinSig   string  `json:"clinical_significance,omitempty"`
	CADD      float64 `json:"cadd_phred,omitempty"`
	GnomadAF  float64 `json:"gnomad_af,omitempty"`
	Gene      string  `json:"gene,omitempty"`
	ClinVarID int     `json:"clinvar_id,omitempty"`
}

func wireToVariant(w wireVariant) *Variant {
	v := &Variant{ID: w.ID}
	if w.DBSnp != nil {
		v.RsID = w.DBSnp.Rsid
	}
	if w.CADD != nil {
		v.CADD = w.CADD.Phred
	}
	if w.GnomadExome != nil {
		v.GnomadAF = w.GnomadExome.AF.AF
	}
	if w.DbNSFP != nil {
		v.Gene = w.DbNSFP.GeneName
	}
	if w.ClinVar != nil {
		v.ClinVarID = w.ClinVar.VariantID
		if w.ClinVar.RCV != nil {
			v.ClinSig = w.ClinVar.RCV.ClinSig
		}
	}
	return v
}

// --- client ---

// Client talks to MyVariant.info over HTTP.
type Client struct {
	HTTP      *http.Client
	UserAgent string
	BaseURL   string
	// Rate is the minimum gap between requests. Zero means no pacing.
	Rate    time.Duration
	Retries int

	last time.Time
}

// NewClient returns a Client with sensible defaults: a 30s timeout, a 300ms
// minimum gap between requests, and 3 retries on transient errors.
func NewClient() *Client {
	return &Client{
		HTTP:      &http.Client{Timeout: 30 * time.Second},
		UserAgent: DefaultUserAgent,
		BaseURL:   baseURL,
		Rate:      300 * time.Millisecond,
		Retries:   3,
	}
}

// SearchVariants searches for variants matching query.
// Returns the matching variants, the total count, and any error.
func (c *Client) SearchVariants(ctx context.Context, query string, limit int, assembly string) ([]*Variant, int, error) {
	if limit <= 0 {
		limit = 10
	}
	params := url.Values{}
	params.Set("q", query)
	params.Set("size", fmt.Sprintf("%d", limit))
	params.Set("fields", defaultFields)
	if assembly != "" {
		params.Set("assembly", assembly)
	}
	rawURL := c.BaseURL + "/query?" + params.Encode()

	var resp wireSearchResp
	if err := c.getJSON(ctx, rawURL, &resp); err != nil {
		return nil, 0, err
	}
	out := make([]*Variant, 0, len(resp.Hits))
	for _, h := range resp.Hits {
		out = append(out, wireToVariant(h))
	}
	return out, resp.Total, nil
}

// GetVariant fetches a single variant by HGVS id or rsID.
func (c *Client) GetVariant(ctx context.Context, variantID string, assembly string) (*Variant, error) {
	params := url.Values{}
	params.Set("fields", defaultFields)
	if assembly != "" {
		params.Set("assembly", assembly)
	}
	// URL-encode the variant ID (HGVS strings contain >, which must be encoded)
	rawURL := c.BaseURL + "/variant/" + url.PathEscape(variantID) + "?" + params.Encode()

	var w wireVariant
	if err := c.getJSON(ctx, rawURL, &w); err != nil {
		return nil, err
	}
	return wireToVariant(w), nil
}

// getJSON fetches rawURL and decodes the JSON body into out.
func (c *Client) getJSON(ctx context.Context, rawURL string, out any) error {
	body, err := c.Get(ctx, rawURL)
	if err != nil {
		return err
	}
	return json.Unmarshal(body, out)
}

// Get fetches url and returns the response body. It paces and retries according
// to the client's settings.
func (c *Client) Get(ctx context.Context, rawURL string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.Retries; attempt++ {
		if attempt > 0 {
			d := time.Duration(attempt) * 500 * time.Millisecond
			if d > 5*time.Second {
				d = 5 * time.Second
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(d):
			}
		}
		body, retry, err := c.do(ctx, rawURL)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retry {
			return nil, err
		}
	}
	return nil, fmt.Errorf("get %s: %w", rawURL, lastErr)
}

func (c *Client) do(ctx context.Context, rawURL string) (body []byte, retry bool, err error) {
	c.pace()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, true, fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("http %d", resp.StatusCode)
	}

	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, true, err
	}
	return b, false, nil
}

// pace blocks until at least Rate has passed since the previous request.
func (c *Client) pace() {
	if c.Rate <= 0 {
		return
	}
	if wait := c.Rate - time.Since(c.last); wait > 0 {
		time.Sleep(wait)
	}
	c.last = time.Now()
}

// normalizeRsID ensures the string has the "rs" prefix.
func normalizeRsID(rsid string) string {
	rsid = strings.TrimSpace(rsid)
	if !strings.HasPrefix(rsid, "rs") {
		return "rs" + rsid
	}
	return rsid
}
