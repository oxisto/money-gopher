package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/graph-gophers/graphql-go"

	"github.com/oxisto/money-gopher/internal/auth"
	"github.com/oxisto/money-gopher/internal/divvydiary"
	"github.com/oxisto/money-gopher/internal/finance"
	"github.com/oxisto/money-gopher/internal/persistence"
)

// divvyDiary returns a DivvyDiary client with the signed-in login's key,
// or nil when it has stored none. The key belongs to the login, not to a
// person: one DivvyDiary account serves every person the login may see.
func (r *RootResolver) divvyDiary(ctx context.Context) (*divvydiary.Client, error) {
	user, err := auth.UserFromContext(ctx)
	if err != nil {
		return nil, err
	}
	key, err := r.db.GetDivvyDiaryKey(ctx, user.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return r.divvyDiaryClient(key), nil
}

func (r *RootResolver) divvyDiaryClient(key string) *divvydiary.Client {
	c := divvydiary.New(key)
	if r.divvyDiaryURL != "" {
		c.BaseURL = r.divvyDiaryURL
	}
	return c
}

// DivvyDiaryResolver resolves the DivvyDiary type.
type DivvyDiaryResolver struct {
	root   *RootResolver
	client *divvydiary.Client

	once sync.Once
	ps   []divvydiary.Portfolio
	err  error
}

func (r *DivvyDiaryResolver) Configured() bool { return r.client != nil }

// load asks DivvyDiary for the portfolios once per request, through the
// short cache: the settings page asks on every load.
func (r *DivvyDiaryResolver) load(ctx context.Context) {
	r.once.Do(func() {
		if r.client != nil {
			r.ps, r.err = r.root.divvyDiaryPortfolios(ctx, r.client)
		}
	})
}

// Portfolios resolves DivvyDiary.portfolios. When DivvyDiary cannot be
// asked, the list is empty and error says why: one failing call must not
// take the whole settings page with it.
func (r *DivvyDiaryResolver) Portfolios(ctx context.Context) []*DivvyDiaryPortfolioResolver {
	r.load(ctx)
	out := make([]*DivvyDiaryPortfolioResolver, len(r.ps))
	for i, p := range r.ps {
		out[i] = &DivvyDiaryPortfolioResolver{p}
	}
	return out
}

// Error resolves DivvyDiary.error.
func (r *DivvyDiaryResolver) Error(ctx context.Context) *string {
	r.load(ctx)
	if r.err == nil {
		return nil
	}
	msg := "could not read the portfolios from DivvyDiary: " + r.err.Error()
	var e *divvydiary.Error
	if errors.As(r.err, &e) && (e.Status == 401 || e.Status == 403) {
		msg = "DivvyDiary does not accept the stored key any more; connect a new one"
	}
	return &msg
}

// divvyDiaryPortfolios is a DivvyDiary account's portfolios, remembered
// for five minutes after a successful answer.
func (r *RootResolver) divvyDiaryPortfolios(ctx context.Context, client *divvydiary.Client) ([]divvydiary.Portfolio, error) {
	r.ddMu.Lock()
	if c, ok := r.ddCache[client.APIKey]; ok && time.Since(c.at) < 5*time.Minute {
		r.ddMu.Unlock()
		return c.ps, nil
	}
	r.ddMu.Unlock()
	ps, err := client.Portfolios(ctx)
	if err != nil {
		return nil, err
	}
	r.ddMu.Lock()
	if r.ddCache == nil {
		r.ddCache = map[string]cachedPortfolios{}
	}
	r.ddCache[client.APIKey] = cachedPortfolios{at: time.Now(), ps: ps}
	r.ddMu.Unlock()
	return ps, nil
}

type cachedPortfolios struct {
	at time.Time
	ps []divvydiary.Portfolio
}

// DivvyDiaryPortfolioResolver resolves the DivvyDiaryPortfolio type.
type DivvyDiaryPortfolioResolver struct{ p divvydiary.Portfolio }

func (r *DivvyDiaryPortfolioResolver) ID() graphql.ID {
	return graphql.ID(strconv.FormatInt(r.p.ID, 10))
}
func (r *DivvyDiaryPortfolioResolver) Name() string { return r.p.Name }

// DivvyDiary resolves Query.divvyDiary.
func (r *RootResolver) DivvyDiary(ctx context.Context) (*DivvyDiaryResolver, error) {
	client, err := r.divvyDiary(ctx)
	if err != nil {
		return nil, err
	}
	return &DivvyDiaryResolver{root: r, client: client}, nil
}

// SetDivvyDiaryKey resolves Mutation.setDivvyDiaryKey. A key DivvyDiary
// does not accept is refused rather than stored, so a typo shows at once
// and not at the first upload.
func (r *RootResolver) SetDivvyDiaryKey(ctx context.Context, args struct{ Key *string }) (*DivvyDiaryResolver, error) {
	user, err := auth.UserFromContext(ctx)
	if err != nil {
		return nil, err
	}
	key := ""
	if args.Key != nil {
		key = strings.TrimSpace(*args.Key)
	}
	if key == "" {
		if err := r.db.DeleteDivvyDiaryKey(ctx, user.ID); err != nil {
			return nil, err
		}
		return &DivvyDiaryResolver{root: r}, nil
	}
	client := r.divvyDiaryClient(key)
	if _, err := client.Portfolios(ctx); err != nil {
		var e *divvydiary.Error
		if errors.As(err, &e) && (e.Status == 401 || e.Status == 403) {
			return nil, errors.New("DivvyDiary does not accept this API key")
		}
		return nil, fmt.Errorf("could not check the key with DivvyDiary: %w", err)
	}
	if err := r.db.SetDivvyDiaryKey(ctx, persistence.SetDivvyDiaryKeyParams{
		UserID:    user.ID,
		ApiKey:    key,
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		return nil, err
	}
	return &DivvyDiaryResolver{root: r, client: client}, nil
}

// DivvyDiaryPortfolioID resolves Portfolio.divvyDiaryPortfolioID.
func (r *PortfolioResolver) DivvyDiaryPortfolioID() *graphql.ID {
	if !r.portfolio.DivvydiaryPortfolioID.Valid {
		return nil
	}
	id := graphql.ID(strconv.FormatInt(r.portfolio.DivvydiaryPortfolioID.Int64, 10))
	return &id
}

// LinkDivvyDiaryPortfolio resolves Mutation.linkDivvyDiaryPortfolio.
func (r *RootResolver) LinkDivvyDiaryPortfolio(ctx context.Context, args struct {
	PortfolioID           graphql.ID
	DivvyDiaryPortfolioID *graphql.ID
}) (*PortfolioResolver, error) {
	person, err := auth.PersonFromContext(ctx)
	if err != nil {
		return nil, err
	}
	var target sql.NullInt64
	if args.DivvyDiaryPortfolioID != nil {
		id, err := strconv.ParseInt(string(*args.DivvyDiaryPortfolioID), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid DivvyDiary portfolio %q", *args.DivvyDiaryPortfolioID)
		}
		target = sql.NullInt64{Int64: id, Valid: true}
	}
	p, err := r.db.SetPortfolioDivvyDiary(ctx, persistence.SetPortfolioDivvyDiaryParams{
		DivvydiaryPortfolioID: target,
		ID:                    string(args.PortfolioID),
		PersonID:              person.ID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("portfolio %q not found", args.PortfolioID)
	} else if err != nil {
		return nil, err
	}
	return &PortfolioResolver{db: r.db, portfolio: p}, nil
}

// DivvyDiarySyncResolver resolves the DivvyDiarySync type.
type DivvyDiarySyncResolver struct{ securities, activities int }

func (r *DivvyDiarySyncResolver) Securities() int32 { return int32(r.securities) }
func (r *DivvyDiarySyncResolver) Activities() int32 { return int32(r.activities) }

// SyncDivvyDiary resolves Mutation.syncDivvyDiary.
func (r *RootResolver) SyncDivvyDiary(ctx context.Context, args struct{ PortfolioID graphql.ID }) (*DivvyDiarySyncResolver, error) {
	person, err := auth.PersonFromContext(ctx)
	if err != nil {
		return nil, err
	}
	p, err := r.db.GetPortfolio(ctx, persistence.GetPortfolioParams{ID: string(args.PortfolioID), PersonID: person.ID})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("portfolio %q not found", args.PortfolioID)
	} else if err != nil {
		return nil, err
	}
	if !p.DivvydiaryPortfolioID.Valid {
		return nil, errors.New("this depot is not linked to a DivvyDiary portfolio")
	}
	client, err := r.divvyDiary(ctx)
	if err != nil {
		return nil, err
	}
	if client == nil {
		return nil, errors.New("no DivvyDiary API key is stored")
	}
	// DivvyDiary's import replaces a portfolio's contents, and a person
	// may keep several depots there as one portfolio: every depot linked
	// to it goes up together, or each sync would erase the others.
	depots, err := r.db.ListPortfolios(ctx, person.ID)
	if err != nil {
		return nil, err
	}
	var txs []*persistence.Transaction
	for _, d := range depots {
		if d.DivvydiaryPortfolioID != p.DivvydiaryPortfolioID {
			continue
		}
		dtxs, err := r.db.ListTransactionsByPortfolio(ctx, sql.NullString{String: d.ID, Valid: true})
		if err != nil {
			return nil, err
		}
		txs = append(txs, dtxs...)
	}
	holdings, activities, err := divvyDiaryUpload(ctx, r.db, txs, time.Now())
	if err != nil {
		return nil, err
	}
	if len(holdings) == 0 {
		return &DivvyDiarySyncResolver{}, nil
	}
	if err := client.Import(ctx, p.DivvydiaryPortfolioID.Int64, holdings, activities); err != nil {
		return nil, fmt.Errorf("DivvyDiary refused the upload: %w", err)
	}
	return &DivvyDiarySyncResolver{securities: len(holdings), activities: len(activities)}, nil
}

// divvyDiaryUpload builds what a depot's upload sends, as Portfolio
// Performance does: every security with an ISIN that is held now or was
// traded, with today's units and average purchase price, and every
// purchase and sale. A delivery in or out counts as a purchase or sale,
// since DivvyDiary knows nothing else.
func divvyDiaryUpload(ctx context.Context, db *persistence.DB, txs []*persistence.Transaction, now time.Time) ([]divvydiary.Holding, []divvydiary.Activity, error) {
	isins := map[string]string{}
	isinOf := func(securityID string) (string, error) {
		if isin, ok := isins[securityID]; ok {
			return isin, nil
		}
		ids, err := db.ListSecurityIdentifiers(ctx, securityID)
		if err != nil {
			return "", err
		}
		isin := ""
		for _, id := range ids {
			if id.Kind == "ISIN" {
				isin = id.Value
				break
			}
		}
		isins[securityID] = isin
		return isin, nil
	}

	snap := finance.SnapshotAt(txs, now, func(string, string, time.Time) (persistence.Decimal, bool) {
		return persistence.Decimal{}, false
	})
	held := map[string]*finance.Position{}
	for _, pos := range snap.Positions {
		held[pos.SecurityID] = pos
	}

	var activities []divvydiary.Activity
	traded := map[string]bool{}
	for _, tx := range txs {
		var typ string
		switch tx.Type {
		case "BUY", "DELIVERY_INBOUND":
			typ = "BUY"
		case "SELL", "DELIVERY_OUTBOUND":
			typ = "SELL"
		default:
			continue
		}
		if !tx.SecurityID.Valid || tx.Time.After(now) {
			continue
		}
		isin, err := isinOf(tx.SecurityID.String)
		if err != nil {
			return nil, nil, err
		}
		if isin == "" {
			continue
		}
		at := tx.Time.UTC()
		// A booking without a time of day is noon: midnight UTC would show
		// as the previous day west of Greenwich.
		if at.Hour() == 0 && at.Minute() == 0 && at.Second() == 0 {
			at = at.Add(12 * time.Hour)
		}
		price := tx.Price
		if tx.FxRate.Valid && tx.FxRate.Sign() > 0 {
			price = tx.Price.Div(tx.FxRate)
		}
		// Cents, so the gross carries no binary rounding noise.
		gross := float64(price.MulFloat(tx.Units).MulInt(100).RoundToInt64()) / 100
		// DivvyDiary takes neither fees nor taxes below zero. Negative fees
		// are money a trade brought in beyond its price, which for a bond
		// is the accrued interest; a tax refund on a trade has no place
		// there and is left out.
		fees, accrued := float64(tx.Fees)/100, 0.0
		if fees < 0 {
			fees, accrued = 0, -fees
		}
		taxes := max(float64(tx.Taxes)/100, 0)
		activities = append(activities, divvydiary.Activity{
			Type:            typ,
			ISIN:            isin,
			Time:            at,
			Quantity:        tx.Units,
			Amount:          gross,
			Fees:            fees,
			Taxes:           taxes,
			AccruedInterest: accrued,
			Currency:        tx.Currency,
			Broker:          "moneygopher",
			Reference:       tx.ID,
		})
		traded[tx.SecurityID.String] = true
	}

	slices.SortStableFunc(activities, func(a, b divvydiary.Activity) int { return a.Time.Compare(b.Time) })

	var holdings []divvydiary.Holding
	seen := map[string]bool{}
	add := func(securityID string) error {
		if seen[securityID] {
			return nil
		}
		seen[securityID] = true
		isin, err := isinOf(securityID)
		if err != nil || isin == "" {
			return err
		}
		h := divvydiary.Holding{ISIN: isin}
		if pos := held[securityID]; pos != nil && pos.Units > 0 {
			h.Quantity = pos.Units
			if pos.PurchaseValue > 0 {
				h.BuyIn = &divvydiary.Price{Price: float64(pos.PurchaseValue) / 100 / pos.Units, Currency: pos.Currency}
			}
		}
		holdings = append(holdings, h)
		return nil
	}
	for _, pos := range snap.Positions {
		if err := add(pos.SecurityID); err != nil {
			return nil, nil, err
		}
	}
	for securityID := range traded {
		if err := add(securityID); err != nil {
			return nil, nil, err
		}
	}
	return holdings, activities, nil
}
