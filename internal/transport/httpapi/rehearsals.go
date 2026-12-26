package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/httpapi/oas"
)

// CreateRehearsal implements POST /api/v1/rehearsals.
func (s server) CreateRehearsal(ctx context.Context, req oas.CreateRehearsalRequestObject) (oas.CreateRehearsalResponseObject, error) {
	r, err := s.deps.Rehearsals.Create(ctx, rehearsal.Spec{
		Name: req.Body.Name, SchemaSQL: req.Body.SchemaSql, MigrationSQL: req.Body.MigrationSql,
		Settings: fromSettings(req.Body.Settings),
	})
	if err != nil {
		return nil, err
	}
	return oas.CreateRehearsal201JSONResponse(toRehearsal(r)), nil
}

// GetRehearsal implements GET /api/v1/rehearsals/{id}.
func (s server) GetRehearsal(ctx context.Context, req oas.GetRehearsalRequestObject) (oas.GetRehearsalResponseObject, error) {
	r, err := s.deps.Rehearsals.Get(ctx, req.Id.String())
	if err != nil {
		return nil, err
	}
	return oas.GetRehearsal200JSONResponse(toRehearsal(r)), nil
}

// CancelRehearsal implements POST /api/v1/rehearsals/{id}/cancel.
func (s server) CancelRehearsal(ctx context.Context, req oas.CancelRehearsalRequestObject) (oas.CancelRehearsalResponseObject, error) {
	r, err := s.deps.Rehearsals.Cancel(ctx, req.Id.String())
	if err != nil {
		return nil, err
	}
	return oas.CancelRehearsal200JSONResponse(toRehearsal(r)), nil
}

// ListRehearsals implements GET /api/v1/rehearsals.
func (s server) ListRehearsals(ctx context.Context, req oas.ListRehearsalsRequestObject) (oas.ListRehearsalsResponseObject, error) {
	before, limit := "", 0 // zero means the default
	if req.Params.Before != nil {
		before = req.Params.Before.String()
	}
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
	}
	page, err := s.deps.Rehearsals.List(ctx, before, limit)
	if err != nil {
		return nil, err
	}
	out := oas.ListRehearsals200JSONResponse{Items: make([]oas.RehearsalSummary, 0, len(page.Items))}
	for _, r := range page.Items {
		out.Items = append(out.Items, oas.RehearsalSummary{
			Id: uuid.MustParse(r.ID), Name: r.Name, Status: oas.RehearsalStatus(r.Status), Verdict: optional(oas.Verdict(r.Verdict)),
			CreatedAt: r.CreatedAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
		})
	}
	if page.Next != "" {
		next := uuid.MustParse(page.Next)
		out.Next = &next
	}
	return out, nil
}

// GetReport implements GET /api/v1/rehearsals/{id}/report.
func (s server) GetReport(ctx context.Context, req oas.GetReportRequestObject) (oas.GetReportResponseObject, error) {
	report, err := s.deps.Rehearsals.Report(ctx, req.Id.String())
	if err != nil {
		return nil, err
	}
	out, err := toReport(report)
	return oas.GetReport200JSONResponse(out), err
}

// toReport relies on both types having the same JSON. A test makes sure of it.
func toReport(in rehearsal.Report) (oas.Report, error) {
	var out oas.Report
	document, err := json.Marshal(in)
	if err != nil {
		return out, fmt.Errorf("write report: %w", err)
	}
	strict := json.NewDecoder(bytes.NewReader(document))
	strict.DisallowUnknownFields()
	if err := strict.Decode(&out); err != nil {
		return out, fmt.Errorf("convert report: %w", err)
	}
	return out, nil
}

// optional leaves an empty value out of the JSON.
func optional[T ~string](value T) *T {
	if value == "" {
		return nil
	}
	return &value
}

// fromSettings fills in the defaults for whatever the caller left out.
func fromSettings(in *oas.RehearsalSettings) rehearsal.Settings {
	out := rehearsal.DefaultSettings()
	if in == nil {
		return out
	}
	set(&out.PostgresVersion, in.PostgresVersion)
	set(&out.Rows, in.Rows)
	set(&out.TrafficRate, in.TrafficRate)
	set(&out.OneTransaction, in.OneTransaction)
	return out
}

func set[T any](target, value *T) {
	if value != nil {
		*target = *value
	}
}

// toRehearsal may use MustParse, because we made the ID ourselves.
func toRehearsal(r rehearsal.Rehearsal) oas.Rehearsal {
	return oas.Rehearsal{
		Id: uuid.MustParse(r.ID), Name: r.Name, Status: oas.RehearsalStatus(r.Status), Verdict: optional(oas.Verdict(r.Verdict)),
		Problem: optional(r.Problem), CreatedAt: r.CreatedAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
		SchemaSql: r.SchemaSQL, MigrationSql: r.MigrationSQL,
		Settings: oas.RehearsalSettings{
			PostgresVersion: &r.Settings.PostgresVersion, Rows: &r.Settings.Rows,
			TrafficRate: &r.Settings.TrafficRate, OneTransaction: &r.Settings.OneTransaction,
		},
	}
}
