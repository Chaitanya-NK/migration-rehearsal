# Test conditions

A rehearsal is only as good as its conditions. A project keeps them, and every rehearsal can change them.

## Your real table sizes

Normally, every table gets the same number of rows. In production, `orders` may have 48 million rows, and `countries` 249. That decides which migration is dangerous.

1. Choose **Use my real table sizes**, and copy the [query](../web/apps/console/src/lib/table-sizes.sql).
2. Run it in production. It reads only the estimates that PostgreSQL keeps anyway, so it takes a moment and reads none of your rows.
3. Paste the result, and choose **Use these sizes**. In the settings of a project, it then counts for every rehearsal, also for pull requests.

- A table gets its real size, up to **Most rows in a table**. That can be 5 million.
- For a larger one, the report estimates the time with all your rows. Keep **Repeat at two table sizes** on for that.
- A table that is not in the result is new or empty, so it gets 100 rows.

In the terminal, save the result to a file:

```bash
psql -At "$DATABASE_URL" -f web/apps/console/src/lib/table-sizes.sql > sizes.json
go run ./cmd/rehearse run --schema schema.sql --sizes sizes.json --rows 1000000 migration.sql
```

## A slow query at the same time

A change that takes a few milliseconds can still stop a site:

1. Somebody runs a report that reads `orders` for ten minutes. That is harmless.
2. Your `ALTER TABLE orders` needs the table for itself, so it waits for the report.
3. Everyone who comes later waits behind your `ALTER TABLE`, also for a simple `SELECT`.

Choose 5, 10 or 20 seconds under **A slow query at the same time**, and we play the person with the report. It reads every table, from the moment when the migration starts. In the terminal, it is `--slow-query 10s`.

In production, the wait lasts as long as the slowest query on the table, and not only the seconds that you chose.

The safer version then waits only a moment for each lock that stops others. If the table is busy, it lets everybody go on, and tries again a second later, for up to 5 minutes. The moment is half of your limit for Risky.

If your migration has a `lock_timeout` of its own, it gives up during the slow query. We report that as Risky or Dangerous, because the migration is not done, and because the others had to wait until it gave up.
