# Test conditions

A rehearsal is only as good as its conditions. A project keeps them, and every rehearsal can change them.

## A slow query at the same time

A change that takes a few milliseconds can still stop a site:

1. Somebody runs a report that reads `orders` for ten minutes. That is harmless.
2. Your `ALTER TABLE orders` needs the table for itself, so it waits for the report.
3. Everyone who comes later waits behind your `ALTER TABLE`, also for a simple `SELECT`.

Choose 5, 10 or 20 seconds under **A slow query at the same time**, and we play the person with the report. It reads every table, from the moment when the migration starts. In the terminal, it is `--slow-query 10s`.

In production, the wait lasts as long as the slowest query on the table, and not only the seconds that you chose.

The safer version then waits only a moment for each lock that stops others. If the table is busy, it lets everybody go on, and tries again a second later, for up to 5 minutes. The moment is half of your limit for Risky.

If your migration has a `lock_timeout` of its own, it gives up during the slow query. We report that as Risky or Dangerous, because the migration is not done, and because the others had to wait until it gave up.
