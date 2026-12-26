# Contributing

1. Branch from `main` and keep the change small.
2. Run `make check` before you open a pull request.
3. Write commit messages as [Conventional Commits](https://www.conventionalcommits.org), such as `feat(api): add projects`.

## Where code goes

| You are adding | Put it in |
| --- | --- |
| A product rule | `internal/domain` |
| A use case, or an interface it needs | `internal/app` |
| Code that talks to a database, S3 or GitHub | `internal/adapters` |
| An endpoint | `api/openapi.yaml` first, then `make generate`, then `internal/transport/httpapi` |
| A database query | `db/queries`, then `make generate` |
| A screen | `web/apps/console/src/features/<name>` |
| A shared component | Kinetic UI, exported from `web/packages/ui` |

Never edit generated files. Never edit a migration that has been merged; add a new one.

## Adding a Kinetic UI component

```bash
cd web/packages/ui
npx @kineticui/cli add data-table
```

Then export it from `src/index.ts`. Lint stops screens from importing any other component library.
