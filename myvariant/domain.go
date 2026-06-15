package myvariant

import (
	"context"
	"strings"

	"github.com/tamnd/any-cli/kit"
	"github.com/tamnd/any-cli/kit/errs"
)

func init() { kit.Register(Domain{}) }

// Domain is the myvariant driver. It carries no state; the per-run client is
// built by the factory Register hands kit.
type Domain struct{}

// Info describes the scheme, the hostnames a pasted link is matched against, and
// the identity reused for the binary's help and version.
func (Domain) Info() kit.DomainInfo {
	return kit.DomainInfo{
		Scheme: "myvariant",
		Hosts:  []string{Host},
		Identity: kit.Identity{
			Binary: "myvariant",
			Short:  "A command line for MyVariant.info genetic variant annotations.",
			Long: `A command line for MyVariant.info.

myvariant queries MyVariant.info, a BioThings API aggregating 1.5 billion
genetic variant annotations from dbSNP, ClinVar, gnomAD, CADD, and more.
No API key required.`,
			Site: "https://" + Host,
			Repo: "https://github.com/tamnd/myvariant-cli",
		},
	}
}

// Register installs the client factory and every operation onto app.
func (Domain) Register(app *kit.App) {
	app.SetClient(newClient)

	kit.Handle(app, kit.OpMeta{Name: "search", Group: "read", List: true,
		Summary: "Search variants by rsID, HGVS, gene, or keyword (--limit, --assembly)",
		Args:    []kit.Arg{{Name: "query", Help: "rsID, HGVS notation, gene name, or keyword"}}}, searchVariants)

	kit.Handle(app, kit.OpMeta{Name: "variant", Group: "read", Single: true,
		Summary: "Get a single variant by HGVS id or rsID", URIType: "variant", Resolver: true,
		Args: []kit.Arg{{Name: "id", Help: "HGVS variant id (e.g. chr8:g.19819724C>G) or rsID"}}}, getVariant)

	kit.Handle(app, kit.OpMeta{Name: "rsid", Group: "read", Single: true,
		Summary: "Look up a variant by rsID (prepends rs if missing)",
		Args:    []kit.Arg{{Name: "rsid", Help: "rsID (e.g. rs328 or 328)"}}}, getRsID)
}

// newClient builds the client from the host-resolved config.
func newClient(_ context.Context, cfg kit.Config) (any, error) {
	c := NewClient()
	if cfg.UserAgent != "" {
		c.UserAgent = cfg.UserAgent
	}
	if cfg.Rate > 0 {
		c.Rate = cfg.Rate
	}
	if cfg.Retries > 0 {
		c.Retries = cfg.Retries
	}
	if cfg.Timeout > 0 {
		c.HTTP.Timeout = cfg.Timeout
	}
	return c, nil
}

// --- inputs ---

type searchInput struct {
	Query    string  `kit:"arg"          help:"rsID, HGVS, gene, or keyword"`
	Limit    int     `kit:"flag,inherit" help:"max results"`
	Assembly string  `kit:"flag"         help:"genome assembly: hg19 or hg38"`
	Client   *Client `kit:"inject"`
}

type variantInput struct {
	ID       string  `kit:"arg"  help:"HGVS id or rsID"`
	Assembly string  `kit:"flag" help:"genome assembly: hg19 or hg38"`
	Client   *Client `kit:"inject"`
}

type rsidInput struct {
	RsID     string  `kit:"arg"  help:"rsID (with or without rs prefix)"`
	Assembly string  `kit:"flag" help:"genome assembly: hg19 or hg38"`
	Client   *Client `kit:"inject"`
}

// --- handlers ---

func searchVariants(ctx context.Context, in searchInput, emit func(*Variant) error) error {
	limit := in.Limit
	if limit <= 0 {
		limit = 10
	}
	variants, _, err := in.Client.SearchVariants(ctx, in.Query, limit, in.Assembly)
	if err != nil {
		return err
	}
	for _, v := range variants {
		if err := emit(v); err != nil {
			return err
		}
	}
	return nil
}

func getVariant(ctx context.Context, in variantInput, emit func(*Variant) error) error {
	v, err := in.Client.GetVariant(ctx, in.ID, in.Assembly)
	if err != nil {
		return err
	}
	return emit(v)
}

func getRsID(ctx context.Context, in rsidInput, emit func(*Variant) error) error {
	rsid := normalizeRsID(in.RsID)
	v, err := in.Client.GetVariant(ctx, rsid, in.Assembly)
	if err != nil {
		return err
	}
	return emit(v)
}

// Classify turns any accepted input into the canonical (type, id).
func (Domain) Classify(input string) (string, string, error) {
	s := strings.TrimSpace(input)
	if s == "" {
		return "", "", errs.Usage("empty myvariant reference")
	}
	return "variant", s, nil
}

// Locate is the inverse: the live https URL for a (type, id).
func (Domain) Locate(uriType, id string) (string, error) {
	switch uriType {
	case "variant":
		if strings.HasPrefix(id, "rs") {
			return "https://www.ncbi.nlm.nih.gov/snp/" + id, nil
		}
		return "https://myvariant.info/variant/" + id, nil
	default:
		return "", errs.Usage("myvariant has no resource type %q", uriType)
	}
}
