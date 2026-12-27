# Security

Please report a problem privately through **Security > Report a vulnerability** on GitHub, not in a public issue.

This project runs SQL written by other people. Until milestone 6 is finished, let in only people you trust: `SIGN_IN_ALLOWED` lists them.

The local account has no password. It exists only when `APP_ENV` is `development`, so never use that on a server that others can reach.
