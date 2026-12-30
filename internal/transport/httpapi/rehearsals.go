package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/httpapi/oas"
)

// CreateRehearsal implements POST /api/v1/rehearsals.
func (s server) CreateRehearsal(ctx context.Context, req oas.CreateRehearsalRequestObject) (oas.CreateRehearsalResponseObject, error) {
	request := app.Request{Name: req.Body.Name, MigrationSQL: req.Body.MigrationSql, Settings: changeSettings(req.Body.Settings)}
	set(&request.SchemaSQL, req.Body.SchemaSql)
	if req.Body.ProjectId != nil {
		request.ProjectID = req.Body.ProjectId.String()
	}
	r, err := s.deps.Rehearsals.Create(ctx, who(ctx), request)
	if err != nil {
		return nil, err
	}
	return oas.CreateRehearsal201JSONResponse(toRehearsal(r)), nil
}

// GetRehearsal implements GET /api/v1/rehearsals/{id}.
func (s server) GetRehearsal(ctx context.Context, req oas.GetRehearsalRequestObject) (oas.GetRehearsalResponseObject, error) {
	r, err := s.deps.Rehearsals.Get(ctx, who(ctx), req.Id.String())
	if err != nil {
		return nil, err
	}
	return oas.GetRehearsal200JSONResponse(toRehearsal(r)), nil
}

// CancelRehearsal implements POST /api/v1/rehearsals/{id}/cancel.
func (s server) CancelRehearsal(ctx context.Context, req oas.CancelRehearsalRequestObject) (oas.CancelRehearsalResponseObject, error) {
	r, err := s.deps.Rehearsals.Cancel(ctx, who(ctx), req.Id.String())
	if err != nil {
		return nil, err
	}
	return oas.CancelRehearsal200JSONResponse(toRehearsal(r)), nil
}

// RehearseSafer implements POST /api/v1/rehearsals/{id}/safer.
func (s server) RehearseSafer(ctx context.Context, req oas.RehearseSaferRequestObject) (oas.RehearseSaferResponseObject, error) {
	r, err := s.deps.Rehearsals.CreateSafer(ctx, who(ctx), req.Id.String())
	if err != nil {
		return nil, err
	}
	return oas.RehearseSafer200JSONResponse(toRehearsal(r)), nil
}

// GetHints implements POST /api/v1/hints.
func (s server) GetHints(_ context.Context, req oas.GetHintsRequestObject) (oas.GetHintsResponseObject, error) {
	oneTransaction := false
	set(&oneTransaction, req.Body.OneTransaction)
	hints := s.deps.Rehearsals.Hints(req.Body.MigrationSql, oneTransaction)
	out := oas.GetHints200JSONResponse{Hints: make([]oas.Hint, 0, len(hints))}
	for _, h := range hints {
		out.Hints = append(out.Hints, oas.Hint{Line: h.Line, Text: h.Text, Mistake: h.Mistake})
	}
	return out, nil
}

// ListRehearsals implements GET /api/v1/rehearsals.
func (s server) ListRehearsals(ctx context.Context, req oas.ListRehearsalsRequestObject) (oas.ListRehearsalsResponseObject, error) {
	var filter rehearsal.Filter
	limit := 0 // zero means the default
	if req.Params.Before != nil {
		filter.Before = req.Params.Before.String()
	}
	if req.Params.Project != nil {
		filter.Project = req.Params.Project.String()
	}
	if req.Params.Verdict != nil {
		filter.Verdict = rehearsal.Verdict(*req.Params.Verdict)
	}
	set(&filter.Search, req.Params.Search)
	set(&limit, req.Params.Limit)
	page, err := s.deps.Rehearsals.List(ctx, who(ctx), filter, limit)
	if err != nil {
		return nil, err
	}
	out := oas.ListRehearsals200JSONResponse{Items: make([]oas.RehearsalSummary, 0, len(page.Items))}
	for _, r := range page.Items {
		out.Items = append(out.Items, oas.RehearsalSummary{
			Id: uuid.MustParse(r.ID), Name: r.Name, Status: oas.RehearsalStatus(r.Status), Verdict: optional(oas.Verdict(r.Verdict)),
			LongestWaitMs: r.LongestWaitMs, CreatedAt: r.CreatedAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
			ProjectId: optionalID(r.ProjectID), Project: optional(r.Project), PullRequest: toPullRequest(r.PullRequest),
		})
	}
	if page.Next != "" {
		next := uuid.MustParse(page.Next)
		out.Next = &next
	}
	return out, nil
}

// GetRehearsalStats implements GET /api/v1/rehearsal-stats.
func (s server) GetRehearsalStats(ctx context.Context, _ oas.GetRehearsalStatsRequestObject) (oas.GetRehearsalStatsResponseObject, error) {
	stats, err := s.deps.Rehearsals.Stats(ctx, who(ctx))
	if err != nil {
		return nil, err
	}
	return oas.GetRehearsalStats200JSONResponse{
		Total: stats.Total, Dangerous: stats.Dangerous, LongestWaitMs: stats.LongestWaitMs, LongestWaitName: stats.LongestWaitName,
		MedianMs: float64(stats.MedianTime.Milliseconds()), PerDay: stats.PerDay,
	}, nil
}

// GetReport implements GET /api/v1/rehearsals/{id}/report.
func (s server) GetReport(ctx context.Context, req oas.GetReportRequestObject) (oas.GetReportResponseObject, error) {
	report, err := s.deps.Rehearsals.Report(ctx, who(ctx), req.Id.String())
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
	for i := range out.Requests {
		if out.Requests[i].Troubles == nil { // an old report does not have them
			out.Requests[i].Troubles = []oas.Trouble{}
		}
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

func optionalID(id string) *uuid.UUID {
	if id == "" {
		return nil
	}
	parsed := uuid.MustParse(id)
	return &parsed
}

// changeSettings returns a function that changes only what the caller has sent.
func changeSettings(in *oas.RehearsalSettings) func(*rehearsal.Settings) {
	return func(out *rehearsal.Settings) {
		if in == nil {
			return
		}
		set(&out.PostgresVersion, in.PostgresVersion)
		set(&out.Rows, in.Rows)
		set(&out.TrafficRate, in.TrafficRate)
		set(&out.OneTransaction, in.OneTransaction)
		set(&out.Safer, in.Safer)
		set(&out.TwoSizes, in.TwoSizes)
		set(&out.RiskyMs, in.RiskyMs)
		set(&out.DangerousMs, in.DangerousMs)
		set(&out.SlowQuerySeconds, in.SlowQuerySeconds)
		if in.TableSizes != nil {
			out.TableSizes = *in.TableSizes
		}
	}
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
		Problem: optional(r.Problem), LongestWaitMs: r.LongestWaitMs, CreatedAt: r.CreatedAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
		ProjectId: optionalID(r.ProjectID), Project: optional(r.Project), PullRequest: toPullRequest(r.PullRequest),
		SchemaSql: r.SchemaSQL, MigrationSql: r.MigrationSQL, SaferOf: optionalID(r.SaferOf), SaferId: optionalID(r.SaferID),
		Settings: toSettings(r.Settings),
	}
}

func toPullRequest(pr *rehearsal.PullRequest) *oas.PullRequest {
	if pr == nil {
		return nil
	}
	return &oas.PullRequest{
		Repository: pr.Repository, Number: pr.Number, Title: pr.Title,
		Url: fmt.Sprintf("https://github.com/%s/pull/%d", pr.Repository, pr.Number),
	}
}

func toSettings(s rehearsal.Settings) oas.RehearsalSettings {
	sizes := map[string]int64(s.TableSizes.OrEmpty())
	return oas.RehearsalSettings{
		PostgresVersion: &s.PostgresVersion, Rows: &s.Rows, TrafficRate: &s.TrafficRate,
		OneTransaction: &s.OneTransaction, Safer: &s.Safer, TwoSizes: &s.TwoSizes,
		RiskyMs: &s.RiskyMs, DangerousMs: &s.DangerousMs, SlowQuerySeconds: &s.SlowQuerySeconds, TableSizes: &sizes,
	}
}
