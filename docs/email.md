# Email

The worker sends emails with Amazon SES: invitations, and messages about rehearsals. It is optional. Without it, owners copy the link of an invitation and send it themselves.

## Switch it on

Set the sender in `.env`, next to the settings from [secrets](secrets.md):

```bash
EMAIL_FROM=rehearsal@example.com
```

SES must have verified the domain. The role in `infra/dev` may only send as the address in its variable `sender`, so change both together.

## Who gets what

Everybody chooses for themselves under **Settings**, for each of their teams. At first, only the message about dangerous rehearsals is on. We write to the address that GitHub gives us when somebody signs in.

Nobody gets more than one email about a rehearsal. A safer version that we wrote ourselves gets none.

## How it works

An email first goes into the table `emails`, in the same transaction as the invitation. The worker takes it from there, so a problem at AWS never stops anybody. It tries eight times, over about three hours, and then gives up.

It deletes an email as soon as it is sent, because an invitation holds a secret. Our log has only its ID, and never the address.
