package handler

import (
	"context"
	"errors"

	"github.com/naufalhakim23/financi-ally/backend/api"
	"github.com/naufalhakim23/financi-ally/backend/internal/finance"
	"github.com/naufalhakim23/financi-ally/backend/internal/holdings"
)

var errOversell = api.Error{Code: "oversell", Message: "you would hold a negative quantity"}

func (s *ServerImpl) ListInstruments(ctx context.Context, _ api.ListInstrumentsRequestObject) (api.ListInstrumentsResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.hold.ListInstruments(ctx, uid)
	if err != nil {
		return nil, err
	}
	return api.ListInstruments200JSONResponse{Instruments: list}, nil
}

func (s *ServerImpl) CreateInstrument(ctx context.Context, req api.CreateInstrumentRequestObject) (api.CreateInstrumentResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	in, err := s.hold.CreateInstrument(ctx, uid, *req.Body)
	switch {
	case errors.Is(err, holdings.ErrInvalid):
		return api.CreateInstrument400JSONResponse(errInvalid), nil
	case errors.Is(err, holdings.ErrUnknownSymbol):
		return api.CreateInstrument404JSONResponse(api.Error{Code: "unknown_symbol", Message: "the price source has no such symbol"}), nil
	case errors.Is(err, holdings.ErrConflict):
		return api.CreateInstrument409JSONResponse(api.Error{Code: "exists", Message: "you already have an instrument with this symbol"}), nil
	case err != nil:
		return nil, err
	}
	return api.CreateInstrument201JSONResponse(in), nil
}

func (s *ServerImpl) SetPrice(ctx context.Context, req api.SetPriceRequestObject) (api.SetPriceResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.hold.SetPrice(ctx, uid, req.Id, *req.Body)
	switch {
	case errors.Is(err, holdings.ErrInvalid):
		return api.SetPrice400JSONResponse(errInvalid), nil
	case errors.Is(err, holdings.ErrNotFound):
		return api.SetPrice404JSONResponse(errNotFound), nil
	case err != nil:
		return nil, err
	}
	return api.SetPrice200JSONResponse(p), nil
}

// RefreshPrices refetches public prices; any signed-in user may ask, at most
// once per cooldown across the server.
func (s *ServerImpl) RefreshPrices(ctx context.Context, _ api.RefreshPricesRequestObject) (api.RefreshPricesResponseObject, error) {
	if !s.priceCooldown.take() {
		return api.RefreshPrices429JSONResponse(api.Error{Code: "rate_limited", Message: "prices were refreshed in the last 5 minutes"}), nil
	}
	n, failed, err := s.hold.RefreshPrices(ctx)
	if err != nil {
		return nil, err
	}
	return api.RefreshPrices200JSONResponse{Count: n, Failed: failed}, nil
}

func (s *ServerImpl) ListTrades(ctx context.Context, req api.ListTradesRequestObject) (api.ListTradesResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.hold.ListTrades(ctx, uid, req.Params.InstrumentId)
	if err != nil {
		return nil, err
	}
	return api.ListTrades200JSONResponse{Trades: list}, nil
}

func (s *ServerImpl) CreateTrade(ctx context.Context, req api.CreateTradeRequestObject) (api.CreateTradeResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	t, err := s.hold.CreateTrade(ctx, uid, *req.Body)
	switch {
	case errors.Is(err, holdings.ErrInvalid):
		return api.CreateTrade400JSONResponse(errInvalid), nil
	case errors.Is(err, holdings.ErrNotFound):
		return api.CreateTrade404JSONResponse(errNotFound), nil
	case errors.Is(err, holdings.ErrOversell):
		return api.CreateTrade409JSONResponse(errOversell), nil
	case err != nil:
		return nil, err
	}
	return api.CreateTrade201JSONResponse(t), nil
}

func (s *ServerImpl) DeleteTrade(ctx context.Context, req api.DeleteTradeRequestObject) (api.DeleteTradeResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	err = s.hold.DeleteTrade(ctx, uid, req.Id)
	switch {
	case errors.Is(err, holdings.ErrNotFound):
		return api.DeleteTrade404JSONResponse(errNotFound), nil
	case errors.Is(err, holdings.ErrOversell):
		return api.DeleteTrade409JSONResponse(errOversell), nil
	case err != nil:
		return nil, err
	}
	return api.DeleteTrade204Response{}, nil
}

func (s *ServerImpl) ListHoldings(ctx context.Context, _ api.ListHoldingsRequestObject) (api.ListHoldingsResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.hold.ListHoldings(ctx, uid)
	if err != nil {
		return nil, err
	}
	return api.ListHoldings200JSONResponse{Holdings: list}, nil
}

func (s *ServerImpl) ListNews(ctx context.Context, req api.ListNewsRequestObject) (api.ListNewsResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	limit := 20
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
	}
	items, fresh, err := s.hold.ListNews(ctx, uid, req.Id, limit)
	switch {
	case errors.Is(err, holdings.ErrNotFound):
		return api.ListNews404JSONResponse(errNotFound), nil
	case err != nil:
		return nil, err
	}
	return api.ListNews200JSONResponse{Items: items, Fresh: fresh}, nil
}

func (s *ServerImpl) GetChart(ctx context.Context, req api.GetChartRequestObject) (api.GetChartResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.hold.Chart(ctx, uid, req.Id)
	switch {
	case errors.Is(err, holdings.ErrNotFound):
		return api.GetChart404JSONResponse(errNotFound), nil
	case err != nil:
		return nil, err
	}
	return api.GetChart200JSONResponse(c), nil
}

func (s *ServerImpl) GetFundamentals(ctx context.Context, req api.GetFundamentalsRequestObject) (api.GetFundamentalsResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	f, err := s.hold.Fundamentals(ctx, uid, req.Id)
	switch {
	case errors.Is(err, holdings.ErrNotFound):
		return api.GetFundamentals404JSONResponse(errNotFound), nil
	case err != nil:
		return nil, err
	}
	return api.GetFundamentals200JSONResponse(f), nil
}

func (s *ServerImpl) GetPortfolioHistory(ctx context.Context, req api.GetPortfolioHistoryRequestObject) (api.GetPortfolioHistoryResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	cur := "IDR"
	if req.Params.Currency != nil {
		cur = *req.Params.Currency
	}
	h, err := s.hold.PortfolioHistory(ctx, uid, cur)
	if err != nil {
		return nil, err
	}
	return api.GetPortfolioHistory200JSONResponse(h), nil
}

// --- trade import -----------------------------------------------------------

func (s *ServerImpl) PreviewTradeImport(ctx context.Context, req api.PreviewTradeImportRequestObject) (api.PreviewTradeImportResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.hold.PreviewTradeImport(ctx, uid, req.Id, req.Body.Csv, req.Body.Mapping)
	switch {
	case errors.Is(err, holdings.ErrNotFound):
		return api.PreviewTradeImport404JSONResponse(errNotFound), nil
	case errors.Is(err, finance.ErrBadCSV):
		return api.PreviewTradeImport400JSONResponse(api.Error{Code: "invalid_input", Message: err.Error()}), nil
	case err != nil:
		return nil, err
	}
	return api.PreviewTradeImport200JSONResponse(p), nil
}

func (s *ServerImpl) CommitTradeImport(ctx context.Context, req api.CommitTradeImportRequestObject) (api.CommitTradeImportResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	res, err := s.hold.ImportTrades(ctx, uid, req.Id, *req.Body)
	switch {
	case errors.Is(err, holdings.ErrInvalid):
		return api.CommitTradeImport400JSONResponse(errInvalid), nil
	case errors.Is(err, holdings.ErrNotFound):
		return api.CommitTradeImport404JSONResponse(errNotFound), nil
	case errors.Is(err, holdings.ErrOversell):
		return api.CommitTradeImport409JSONResponse(errOversell), nil
	case err != nil:
		return nil, err
	}
	return api.CommitTradeImport200JSONResponse(res), nil
}
