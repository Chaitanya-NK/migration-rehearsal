# Sign in with GitHub

On your own machine you do not need this, because there is a local account. A public server needs it.

People sign in through a GitHub App. The same app can [check pull requests](github-pull-requests.md).

## 1. Register the app

Open this link. It fills in the form for your own machine:

<https://github.com/settings/apps/new?url=http://localhost:5173&callback_urls[]=http://localhost:5173/api/v1/auth/github/callback&public=false&webhook_active=false>

The link cannot set the permission for email addresses. Set it yourself, and check the other fields:

| Field                                   | Value                                                     |
| --------------------------------------- | --------------------------------------------------------- |
| GitHub App name                         | Any name that is free, such as `rehearsal-your-login-dev` |
| Homepage URL                            | `http://localhost:5173`                                   |
| Callback URL                            | `http://localhost:5173/api/v1/auth/github/callback`       |
| Webhook, Active                         | Off                                                       |
| Account permissions, Email addresses    | Read-only                                                 |
| Where can this GitHub App be installed? | Only on this account                                      |

A public server needs its own app, with its own address in both URLs.

## 2. Copy the client ID and a client secret

On the page of the new app, copy the **Client ID**. Then choose **Credentials** on the left, or stay on **General** in the older layout, and create a new client secret. Copy it at once, because GitHub shows it only once.

Put both into your [secrets](secrets.md), together with the logins that may sign in:

```bash
export GITHUB_CLIENT_ID=Iv23... SIGN_IN_ALLOWED=your-login
read -rs GITHUB_CLIENT_SECRET && export GITHUB_CLIENT_SECRET   # paste it, then press Enter
bin/secrets push GITHUB_CLIENT_ID GITHUB_CLIENT_SECRET SIGN_IN_ALLOWED
```

Never commit the secret. If it leaks, delete it on the same page and generate a new one.

## 3. Restart

```bash
set -a; source .env; set +a
make dev
```

The sign-in page now has the button **Continue with GitHub**.

## Who gets in

Two groups of people can sign in:

- **The logins in `SIGN_IN_ALLOWED`.** They get a team of their own. The value `*` lets in everybody with a GitHub account. Use it only when strangers may run SQL on your server.
- **People with an invitation.** An owner creates a link on the **Team** page. It works for one person, for 7 days. You can also limit it to one GitHub username.

An owner can invite anybody, so choose your owners with the same care as the list. When you remove somebody from their last team, they can no longer sign in, unless they are on the list.

| Role   | Can                                                   |
| ------ | ----------------------------------------------------- |
| Owner  | Do everything, manage the people, and delete projects |
| Member | Start and cancel rehearsals, and change projects      |
| Viewer | Read everything in the team                           |

A session lasts 30 days. We store only a hash of it, and of the secret in an invitation. We forget the access token of GitHub as soon as we know who somebody is.
