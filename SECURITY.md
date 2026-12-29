# Security

Please report a problem privately through **Security > Report a vulnerability** on GitHub, not in a public issue.

This project runs SQL written by other people. Each rehearsal has a PostgreSQL server of its own, in a container without a network, without superuser rights, and with limits for memory, CPU and time. That stops mistakes and simple attacks. It is not enough for strangers, because all containers share the kernel of the server.

So let in only people you trust: `SIGN_IN_ALLOWED` lists them, and an owner of a team can invite others.

There is one supported version, the newest.

The local account has no password. It exists only when `APP_ENV` is `development`, so never use that on a server that others can reach.
