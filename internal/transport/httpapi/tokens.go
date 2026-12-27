package httpapi

import (
	"context"

	"github.com/google/uuid"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/httpapi/oas"
)

// ListTokens implements GET /api/v1/tokens.
func (s server) ListTokens(ctx context.Context, _ oas.ListTokensRequestObject) (oas.ListTokensResponseObject, error) {
	tokens, err := s.deps.Auth.Tokens.List(ctx, who(ctx))
	if err != nil {
		return nil, err
	}
	out := oas.ListTokens200JSONResponse{Items: make([]oas.ApiToken, 0, len(tokens))}
	for _, t := range tokens {
		out.Items = append(out.Items, toToken(t))
	}
	return out, nil
}

// CreateToken implements POST /api/v1/tokens.
func (s server) CreateToken(ctx context.Context, req oas.CreateTokenRequestObject) (oas.CreateTokenResponseObject, error) {
	token, secret, err := s.deps.Auth.Tokens.Create(ctx, who(ctx), req.Body.Name, req.Body.CanRun, req.Body.Days)
	if err != nil {
		return nil, err
	}
	return oas.CreateToken201JSONResponse{Secret: secret, Token: toToken(token)}, nil
}

// RevokeToken implements DELETE /api/v1/tokens/{id}.
func (s server) RevokeToken(ctx context.Context, req oas.RevokeTokenRequestObject) (oas.RevokeTokenResponseObject, error) {
	if err := s.deps.Auth.Tokens.Revoke(ctx, who(ctx), req.Id.String()); err != nil {
		return nil, err
	}
	return oas.RevokeToken204Response{}, nil
}

func toToken(t account.Token) oas.ApiToken {
	return oas.ApiToken{
		Id: uuid.MustParse(t.ID), Name: t.Name, Hint: t.Hint, CanRun: t.CanRun, User: t.User,
		CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt, UsedAt: t.UsedAt,
	}
}

// ListAuditEvents implements GET /api/v1/audit.
func (s server) ListAuditEvents(ctx context.Context, req oas.ListAuditEventsRequestObject) (oas.ListAuditEventsResponseObject, error) {
	before, search, limit := "", "", 0 // zero means the default
	if req.Params.Before != nil {
		before = req.Params.Before.String()
	}
	set(&search, req.Params.Search)
	set(&limit, req.Params.Limit)
	page, err := s.deps.Audit.List(ctx, who(ctx), before, search, limit)
	if err != nil {
		return nil, err
	}
	out := oas.ListAuditEvents200JSONResponse{Items: make([]oas.AuditEvent, 0, len(page.Items)), Next: optionalID(page.Next)}
	for _, e := range page.Items {
		out.Items = append(out.Items, oas.AuditEvent{
			Id: uuid.MustParse(e.ID), At: e.At, Person: e.Person, Token: optional(e.Token), Action: string(e.Action), Target: e.Target,
		})
	}
	return out, nil
}
