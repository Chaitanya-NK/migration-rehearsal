# Checks on pull requests

When a pull request adds a migration, we rehearse it, and GitHub shows the verdict next to your other checks. A dangerous migration can stop the merge.

The worker asks GitHub for news every 30 seconds. GitHub never has to reach us, so this also works on your own machine.

You need the GitHub App from [Sign in with GitHub](github-sign-in.md) first.

## 1. Let the app read pull requests and write checks

1. Open <https://github.com/settings/apps> and choose **Edit** next to your app.
2. Choose **Permissions & events** on the left, and open **Repository permissions**.
3. Set these three. Leave all others as they are.

   | Permission    | Access         |
   | ------------- | -------------- |
   | Checks        | Read and write |
   | Contents      | Read-only      |
   | Pull requests | Read-only      |

4. Choose **Save changes** at the bottom.

## 2. Create a private key

1. On the same page, choose **Credentials** on the left, then **Key pairs**, then **New key**. In the older layout, choose **General** and scroll down to **Private keys**.
2. Your browser downloads a file that ends in `.pem`. GitHub does not keep a copy.
3. Put it into your [secrets](secrets.md). Change the name of the file:

   ```bash
   export GITHUB_PRIVATE_KEY="$(cat ~/Downloads/YOUR-APP.private-key.pem)"
   bin/secrets push GITHUB_PRIVATE_KEY
   ```

4. Delete the `.pem` file. You can create a new key whenever you need one.

The key opens every repository that the app may see. Never commit it, and never paste it into a chat. If it leaks, delete it on the same page.

## 3. Install the app in a repository

1. On the same page, choose **Install App** on the left, and then **Install**.
2. Choose **Only select repositories**, pick yours, and choose **Install**.

If the app was installed before step 1, GitHub asks you there to accept the new permissions.

## 4. Connect a project

Restart with the new setting:

```bash
set -a; source .env; set +a
make dev
```

Open a project, find **Pull requests**, choose the repository and the folder with the migrations, and then **Connect**.

To stop a merge, add a branch rule in the repository that requires the check **Migration rehearsal (your project)**. It appears in the list after the first pull request.

## What we rehearse

- Files that a pull request adds, end in `.sql` and are in the folder or below it. Changes to old files do not count.
- All of them in one rehearsal, in the order of their names. `V2` comes before `V10`.
- Only the way up. We leave out `.down.sql` files, and everything after `-- +goose Down`, `-- +migrate Down` or `-- migrate:down`.
- Each new commit replaces the rehearsal of the one before. If the migrations are the same, the old answer stays.

We leave out pull requests from forks, because anybody can send one and make your machine work.

The rehearsal starts from the newest schema of the project. Upload a new one after you have merged a migration, and then push again if a pull request was already open. A [token](api-tokens.md) lets your CI do that for you.

If the check says that something "already exists", the schema is too new: it contains the migration of this pull request already.

## What GitHub shows

| Verdict                              | Check                                           |
| ------------------------------------ | ----------------------------------------------- |
| Safe                                 | Passes                                          |
| Risky                                | Neutral, which does not stop a merge            |
| Dangerous, or it cannot be rehearsed | Fails, or neutral if you have switched that off |
| No new migrations                    | Skipped, which does not stop a merge            |
