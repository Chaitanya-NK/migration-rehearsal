package integration

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/postgres"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/project"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/apiclient"
)

const oneTable = "CREATE TABLE a (n int);"

func newProject(t *testing.T, client *apiclient.ClientWithResponses, name string) apiclient.Project {
	t.Helper()
	res, err := client.CreateProjectWithResponse(t.Context(), apiclient.NewProject{
		Name: name, SchemaSql: oneTable, Settings: &apiclient.RehearsalSettings{
			Rows: ptr(int64(5000)), OneTransaction: ptr(true), RiskyMs: ptr(300),
			SlowQuerySeconds: ptr(5), TableSizes: &map[string]int64{"a": 48_000_000},
		},
	})
	if err != nil || res.JSON201 == nil {
		t.Fatalf("create project: %v, %s", err, res.Body)
	}
	return *res.JSON201
}

func TestProjectGivesSchemaAndSettings(t *testing.T) {
	client, _, _ := newAPI(t)
	ctx := t.Context()
	p := newProject(t, client, " storefront ")
	if p.Name != "storefront" || len(p.Schemas) != 1 || p.Schemas[0].Number != 1 || p.Schemas[0].Tables != 1 || p.Schemas[0].Size != len(oneTable) ||
		p.Schemas[0].UploadedBy == nil || *p.Schemas[0].UploadedBy != "Local developer" || *p.Settings.Rows != 5000 || *p.Settings.PostgresVersion != 17 {
		t.Errorf("project = %+v", p)
	}

	newer := ""
	for _, code := range []string{"abc", "xyz"} { // the same schema twice counts once, whatever pg_dump adds
		newer = "\\restrict " + code + "\n" + oneTable + "\nCREATE TABLE b (n int);"
		if res, err := client.UploadSchemaWithResponse(ctx, p.Id, apiclient.SchemaUpload{Sql: newer}); err != nil || res.JSON200 == nil || len(res.JSON200.Schemas) != 2 || res.JSON200.Schemas[0].Tables != 2 {
			t.Fatalf("upload: %v, %s", err, res.Body)
		}
	}
	create := func(in apiclient.NewRehearsal) apiclient.Rehearsal {
		t.Helper()
		in.ProjectId = &p.Id
		res, err := client.CreateRehearsalWithResponse(ctx, in)
		if err != nil || res.JSON201 == nil {
			t.Fatalf("create rehearsal: %v, %s", err, res.Body)
		}
		return *res.JSON201
	}
	r := create(apiclient.NewRehearsal{Name: "r1", MigrationSql: "DROP TABLE b"})
	if r.SchemaSql != strings.Replace(newer, "xyz", "abc", 1) || *r.Settings.Rows != 5000 || !*r.Settings.OneTransaction || *r.Settings.RiskyMs != 300 || *r.Settings.DangerousMs != 1000 || r.Project == nil || *r.Project != "storefront" {
		t.Errorf("the project was not used: %+v", r)
	}
	if *r.Settings.SlowQuerySeconds != 5 || (*r.Settings.TableSizes)["a"] != 48_000_000 {
		t.Errorf("the project did not give its conditions: %+v", r.Settings)
	}
	r = create(apiclient.NewRehearsal{
		Name: "r2", MigrationSql: "DROP TABLE x", SchemaSql: ptr("CREATE TABLE x ()"), Settings: &apiclient.RehearsalSettings{Rows: ptr(int64(7))},
	})
	if r.SchemaSql != "CREATE TABLE x ()" || *r.Settings.Rows != 7 || !*r.Settings.OneTransaction {
		t.Errorf("our own values did not win: %+v", r)
	}
	if _, err := client.CreateRehearsalWithResponse(ctx, apiclient.NewRehearsal{Name: "elsewhere", MigrationSql: "SELECT 1", SchemaSql: ptr("s")}); err != nil {
		t.Fatal(err)
	}

	quiet := newProject(t, client, "billing")
	list, err := client.ListProjectsWithResponse(ctx)
	if err != nil || list.JSON200 == nil || len(list.JSON200.Items) != 2 {
		t.Fatalf("list: %v, %s", err, list.Body)
	}
	for _, item := range list.JSON200.Items {
		used := item.Id == p.Id
		if used && (item.Rehearsals != 2 || item.Last == nil || item.Last.Name != "r2" || item.Schema.Number != 2) || !used && (item.Id != quiet.Id || item.Rehearsals != 0 || item.Last != nil) {
			t.Errorf("item = %+v", item)
		}
	}
	mine, err := client.ListRehearsalsWithResponse(ctx, &apiclient.ListRehearsalsParams{Project: &p.Id})
	if err != nil || len(mine.JSON200.Items) != 2 || *mine.JSON200.Items[0].Project != "storefront" {
		t.Errorf("rehearsals of the project = %s, %v", mine.Body, err)
	}

	changed, err := client.UpdateProjectWithResponse(ctx, p.Id, apiclient.ProjectChange{Settings: &apiclient.RehearsalSettings{TrafficRate: ptr(50), DangerousMs: ptr(4000)}})
	if err != nil || changed.JSON200 == nil || changed.JSON200.Name != "storefront" || *changed.JSON200.Settings.TrafficRate != 50 || *changed.JSON200.Settings.Rows != 5000 ||
		*changed.JSON200.Settings.RiskyMs != 300 || *changed.JSON200.Settings.DangerousMs != 4000 {
		t.Errorf("update = %s, %v", changed.Body, err)
	}
	taken, err := client.UpdateProjectWithResponse(ctx, p.Id, apiclient.ProjectChange{Name: ptr("Billing")})
	if err != nil || taken.StatusCode() != http.StatusConflict {
		t.Errorf("a name that is taken = %s, %v", taken.Body, err)
	}

	if res, err := client.DeleteProjectWithResponse(ctx, p.Id); err != nil || res.StatusCode() != http.StatusNoContent {
		t.Fatalf("delete: %v, %s", err, res.Body)
	}
	if kept, err := client.GetRehearsalWithResponse(ctx, r.Id); err != nil || kept.JSON200 == nil || kept.JSON200.ProjectId != nil || kept.JSON200.SchemaSql == "" {
		t.Errorf("after deleting the project, the rehearsal is %s, %v", kept.Body, err)
	}
	if gone, err := client.GetProjectWithResponse(ctx, p.Id); err != nil || gone.StatusCode() != http.StatusNotFound {
		t.Errorf("the deleted project = %s, %v", gone.Body, err)
	}
}

func TestProjectRefusesBadInput(t *testing.T) {
	client, _, _ := newAPI(t)
	newProject(t, client, "storefront")
	for name, c := range map[string]struct {
		in   apiclient.NewProject
		code string
		text string
	}{
		"no name":    {apiclient.NewProject{SchemaSql: oneTable}, "invalid_project", "Give the project a name."},
		"same name":  {apiclient.NewProject{Name: "StoreFront", SchemaSql: oneTable}, "project_name_taken", "already"},
		"no schema":  {apiclient.NewProject{Name: "a"}, "invalid_schema", "The schema is empty."},
		"with rows":  {apiclient.NewProject{Name: "a", SchemaSql: oneTable + "\nCOPY a (n) FROM stdin;\n1\n\\.\n"}, "invalid_schema", "--schema-only"},
		"many rows":  {apiclient.NewProject{Name: "a", SchemaSql: oneTable, Settings: &apiclient.RehearsalSettings{Rows: ptr(int64(1e9))}}, "invalid_project", "rows"},
		"bad limits": {apiclient.NewProject{Name: "a", SchemaSql: oneTable, Settings: &apiclient.RehearsalSettings{RiskyMs: ptr(5000)}}, "invalid_project", "cannot be below"},
		"not a dump": {apiclient.NewProject{Name: "a", SchemaSql: "hello"}, "invalid_schema", "line 1"},
	} {
		res, err := client.CreateProjectWithResponse(t.Context(), c.in)
		if err != nil || res.ApplicationproblemJSONDefault == nil || res.ApplicationproblemJSONDefault.Code != c.code || !strings.Contains(*res.ApplicationproblemJSONDefault.Detail, c.text) {
			t.Errorf("%s: %s, %v", name, res.Body, err)
		}
	}
	unknown := uuid.New()
	res, err := client.CreateRehearsalWithResponse(t.Context(), apiclient.NewRehearsal{Name: "n", MigrationSql: "SELECT 1", ProjectId: &unknown})
	if err != nil || res.StatusCode() != http.StatusNotFound {
		t.Errorf("a rehearsal in an unknown project = %s, %v", res.Body, err)
	}
}

func TestProjectKeepsTheLastSchemas(t *testing.T) {
	client, _, _ := newAPI(t)
	p := newProject(t, client, "storefront")
	errs := make(chan error)
	for i := range 12 { // all at once, so that they compete for the next number
		go func() {
			_, err := client.UploadSchemaWithResponse(t.Context(), p.Id, apiclient.SchemaUpload{Sql: fmt.Sprintf("CREATE TABLE a%d (n int)", i)})
			errs <- err
		}()
	}
	for range 12 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	got, err := client.GetProjectWithResponse(t.Context(), p.Id)
	if err != nil || got.JSON200 == nil {
		t.Fatal(err)
	}
	if s := got.JSON200.Schemas; len(s) != project.KeepSchemas || s[0].Number != 13 || s[len(s)-1].Number != 4 {
		t.Errorf("schemas = %+v", s)
	}
}

func TestProjectsBelongToOneTeam(t *testing.T) {
	client, address, pool := newAPI(t)
	p := newProject(t, client, "storefront")
	token, _, err := newAccounts(pool).SignIn(t.Context(), account.Profile{GitHubID: 9, Login: "mallory"}, "")
	if err != nil {
		t.Fatal(err)
	}
	mallory := clientWithToken(t, address, token)
	newProject(t, mallory, "storefront") // the same name is fine in another team

	get, _ := mallory.GetProjectWithResponse(t.Context(), p.Id)
	change, _ := mallory.UpdateProjectWithResponse(t.Context(), p.Id, apiclient.ProjectChange{Name: ptr("stolen")})
	upload, _ := mallory.UploadSchemaWithResponse(t.Context(), p.Id, apiclient.SchemaUpload{Sql: "CREATE TABLE evil ()"})
	remove, _ := mallory.DeleteProjectWithResponse(t.Context(), p.Id)
	use, _ := mallory.CreateRehearsalWithResponse(t.Context(), apiclient.NewRehearsal{Name: "n", MigrationSql: "SELECT 1", ProjectId: &p.Id})
	for what, status := range map[string]int{
		"get": get.StatusCode(), "change": change.StatusCode(), "upload": upload.StatusCode(), "delete": remove.StatusCode(), "use": use.StatusCode(),
	} {
		if status != http.StatusNotFound {
			t.Errorf("%s by another team = %d, want 404", what, status)
		}
	}
	if list, err := mallory.ListProjectsWithResponse(t.Context()); err != nil || len(list.JSON200.Items) != 1 {
		t.Errorf("list by another team = %s, %v", list.Body, err)
	}
	if mine, err := client.GetProjectWithResponse(t.Context(), p.Id); err != nil || mine.JSON200 == nil || mine.JSON200.Name != "storefront" || len(mine.JSON200.Schemas) != 1 {
		t.Errorf("afterwards, the owner sees %s, %v", mine.Body, err)
	}
}

func TestSaferVersionStaysInTheProject(t *testing.T) {
	client, _, pool := newAPI(t)
	p := newProject(t, client, "storefront")
	res, err := client.CreateRehearsalWithResponse(t.Context(), apiclient.NewRehearsal{Name: "n", MigrationSql: "SELECT 1", ProjectId: &p.Id})
	if err != nil || res.JSON201 == nil {
		t.Fatalf("create: %v, %s", err, res.Body)
	}
	job, err := postgres.NewJobs(pool).Claim(t.Context(), "w", 1e12)
	if err != nil || job == nil {
		t.Fatal(job, err)
	}
	next := job.SaferVersion(rehearsal.Report{Safer: &rehearsal.Safer{SQL: "SELECT 2"}}, uuid.Must(uuid.NewV7()).String(), job.CreatedAt)
	if next == nil || next.ProjectID != p.Id.String() || next.OrgID == "" {
		t.Errorf("next = %+v", next)
	}
}
