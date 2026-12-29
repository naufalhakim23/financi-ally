package handler

import (
	"context"
	"errors"

	"github.com/naufalhakim23/financi-ally/backend/api"
	"github.com/naufalhakim23/financi-ally/backend/internal/finance"
	"github.com/naufalhakim23/financi-ally/backend/internal/scan"
)

// The validator middleware rejects unauthenticated calls to these routes
// before they get here, so a missing principal is a wiring bug, not a 401.
var errNoPrincipal = errors.New("no principal on a protected route")

func userID(ctx context.Context) (string, error) {
	p, ok := PrincipalFrom(ctx)
	if !ok {
		return "", errNoPrincipal
	}
	return p.UserID, nil
}

var (
	errInvalid  = api.Error{Code: "invalid_input", Message: "invalid input"}
	errNotFound = api.Error{Code: "not_found", Message: "not found"}
)

func (s *ServerImpl) ListAccounts(ctx context.Context, _ api.ListAccountsRequestObject) (api.ListAccountsResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	accts, err := s.fin.ListAccounts(ctx, uid)
	if err != nil {
		return nil, err
	}
	return api.ListAccounts200JSONResponse{Accounts: accts}, nil
}

func (s *ServerImpl) CreateAccount(ctx context.Context, req api.CreateAccountRequestObject) (api.CreateAccountResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	a, err := s.fin.CreateAccount(ctx, uid, *req.Body)
	if errors.Is(err, finance.ErrInvalid) {
		return api.CreateAccount400JSONResponse(errInvalid), nil
	}
	if err != nil {
		return nil, err
	}
	return api.CreateAccount201JSONResponse(a), nil
}

func (s *ServerImpl) UpdateAccount(ctx context.Context, req api.UpdateAccountRequestObject) (api.UpdateAccountResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	a, err := s.fin.UpdateAccount(ctx, uid, req.Id, *req.Body)
	switch {
	case errors.Is(err, finance.ErrInvalid):
		return api.UpdateAccount400JSONResponse(errInvalid), nil
	case errors.Is(err, finance.ErrNotFound):
		return api.UpdateAccount404JSONResponse(errNotFound), nil
	case err != nil:
		return nil, err
	}
	return api.UpdateAccount200JSONResponse(a), nil
}

func (s *ServerImpl) DeleteAccount(ctx context.Context, req api.DeleteAccountRequestObject) (api.DeleteAccountResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	err = s.fin.DeleteAccount(ctx, uid, req.Id)
	switch {
	case errors.Is(err, finance.ErrNotFound):
		return api.DeleteAccount404JSONResponse(errNotFound), nil
	case errors.Is(err, finance.ErrConflict):
		return api.DeleteAccount409JSONResponse(api.Error{Code: "has_transactions", Message: "account has transactions; archive it instead"}), nil
	case err != nil:
		return nil, err
	}
	return api.DeleteAccount204Response{}, nil
}

func (s *ServerImpl) ListCategories(ctx context.Context, _ api.ListCategoriesRequestObject) (api.ListCategoriesResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	cats, err := s.fin.ListCategories(ctx, uid)
	if err != nil {
		return nil, err
	}
	return api.ListCategories200JSONResponse{Categories: cats}, nil
}

func (s *ServerImpl) CreateCategory(ctx context.Context, req api.CreateCategoryRequestObject) (api.CreateCategoryResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.fin.CreateCategory(ctx, uid, *req.Body)
	switch {
	case errors.Is(err, finance.ErrInvalid):
		return api.CreateCategory400JSONResponse(errInvalid), nil
	case errors.Is(err, finance.ErrConflict):
		return api.CreateCategory409JSONResponse(api.Error{Code: "exists", Message: "a category with that name and kind exists"}), nil
	case err != nil:
		return nil, err
	}
	return api.CreateCategory201JSONResponse(c), nil
}

func (s *ServerImpl) DeleteCategory(ctx context.Context, req api.DeleteCategoryRequestObject) (api.DeleteCategoryResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	err = s.fin.DeleteCategory(ctx, uid, req.Id)
	if errors.Is(err, finance.ErrNotFound) {
		return api.DeleteCategory404JSONResponse(errNotFound), nil
	}
	if err != nil {
		return nil, err
	}
	return api.DeleteCategory204Response{}, nil
}

func (s *ServerImpl) ListTransactions(ctx context.Context, req api.ListTransactionsRequestObject) (api.ListTransactionsResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	limit := 100
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
	}
	txs, err := s.fin.ListTransactions(ctx, uid, req.Params.AccountId, limit)
	if err != nil {
		return nil, err
	}
	return api.ListTransactions200JSONResponse{Transactions: txs}, nil
}

func (s *ServerImpl) CreateTransaction(ctx context.Context, req api.CreateTransactionRequestObject) (api.CreateTransactionResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	t, err := s.fin.CreateTransaction(ctx, uid, *req.Body)
	// A missing account/category is reported as bad input: the body named it.
	if errors.Is(err, finance.ErrInvalid) || errors.Is(err, finance.ErrNotFound) {
		return api.CreateTransaction400JSONResponse(errInvalid), nil
	}
	if err != nil {
		return nil, err
	}
	return api.CreateTransaction201JSONResponse(t), nil
}

func (s *ServerImpl) DeleteTransaction(ctx context.Context, req api.DeleteTransactionRequestObject) (api.DeleteTransactionResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	err = s.fin.DeleteTransaction(ctx, uid, req.Id)
	if errors.Is(err, finance.ErrNotFound) {
		return api.DeleteTransaction404JSONResponse(errNotFound), nil
	}
	if err != nil {
		return nil, err
	}
	return api.DeleteTransaction204Response{}, nil
}

func (s *ServerImpl) CreateTransfer(ctx context.Context, req api.CreateTransferRequestObject) (api.CreateTransferResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	txs, err := s.fin.CreateTransfer(ctx, uid, *req.Body)
	if errors.Is(err, finance.ErrInvalid) || errors.Is(err, finance.ErrNotFound) {
		return api.CreateTransfer400JSONResponse(errInvalid), nil
	}
	if err != nil {
		return nil, err
	}
	return api.CreateTransfer201JSONResponse{Transactions: txs}, nil
}

// --- import -----------------------------------------------------------------

func (s *ServerImpl) PreviewImport(ctx context.Context, req api.PreviewImportRequestObject) (api.PreviewImportResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.fin.PreviewImport(ctx, uid, req.Id, req.Body.Csv, req.Body.Mapping)
	if errors.Is(err, finance.ErrNotFound) {
		return api.PreviewImport404JSONResponse(errNotFound), nil
	}
	if errors.Is(err, finance.ErrBadCSV) || errors.Is(err, finance.ErrInvalid) {
		return api.PreviewImport400JSONResponse(api.Error{Code: "invalid_input", Message: err.Error()}), nil
	}
	if err != nil {
		return nil, err
	}
	return api.PreviewImport200JSONResponse(p), nil
}

func (s *ServerImpl) CommitImport(ctx context.Context, req api.CommitImportRequestObject) (api.CommitImportResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	res, err := s.fin.CommitImport(ctx, uid, req.Id, req.Body.Rows)
	if errors.Is(err, finance.ErrNotFound) {
		return api.CommitImport404JSONResponse(errNotFound), nil
	}
	if errors.Is(err, finance.ErrInvalid) {
		return api.CommitImport400JSONResponse(errInvalid), nil
	}
	if err != nil {
		return nil, err
	}
	return api.CommitImport200JSONResponse(res), nil
}

// --- picture and email parsing -------------------------------------------------------

func (s *ServerImpl) ScanPicture(ctx context.Context, req api.ScanPictureRequestObject) (api.ScanPictureResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	acc, err := s.fin.GetAccount(ctx, uid, req.Id)
	if errors.Is(err, finance.ErrNotFound) {
		return api.ScanPicture404JSONResponse(errNotFound), nil
	}
	if err != nil {
		return nil, err
	}
	// Free checks first, then claim the scan, then the paid call.
	mime, data, err := "text/plain", []byte(nil), error(nil)
	if req.Body.Text != nil {
		var text string
		text, err = scan.EmailText(*req.Body.Text)
		data = []byte(text)
	} else if req.Body.Image != nil {
		data = *req.Body.Image
		mime, err = scan.CheckImage(data)
	} else {
		err = scan.ErrInvalidImage
	}
	if err != nil {
		return api.ScanPicture400JSONResponse(api.Error{Code: "invalid_input", Message: err.Error()}), nil
	}
	cats, err := s.fin.ListCategories(ctx, uid)
	if err != nil {
		return nil, err
	}
	if err := scan.Reserve(ctx, s.db.Pool, uid, s.scanLimit); errors.Is(err, scan.ErrLimit) {
		return api.ScanPicture429JSONResponse(api.Error{Code: "rate_limited", Message: err.Error()}), nil
	} else if err != nil {
		return nil, err
	}
	drafts, err := s.scan.Extract(ctx, mime, data, cats)
	if err != nil && !errors.Is(err, scan.ErrUnreadable) {
		return nil, err
	}
	rows, err := scan.Rows(drafts, acc.Currency, cats)
	if errors.Is(err, scan.ErrUnreadable) {
		return api.ScanPicture422JSONResponse(api.Error{Code: "unreadable", Message: err.Error()}), nil
	}
	if err := s.fin.FlagImported(ctx, uid, req.Id, rows); err != nil {
		return nil, err
	}
	return api.ScanPicture200JSONResponse(api.ScanResult{Rows: rows}), nil
}
