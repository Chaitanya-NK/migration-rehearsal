# The secrets for development.
#
# Terraform makes the secret but never sees its value, because everything that it
# knows ends up in the state. Set the value with "bin/secrets push".
resource "aws_secretsmanager_secret" "app" {
  name        = "rehearsal/dev"
  description = "Migration Rehearsal on a laptop: the GitHub App and an API token."

  lifecycle {
    prevent_destroy = true
  }
}

# What Jenkins needs on the same laptop. It is separate, so that the product never sees
# the keys of the server.
resource "aws_secretsmanager_secret" "ci" {
  name        = "rehearsal/ci"
  description = "Jenkins on a laptop: its password, a GitHub token and the key of the server."

  lifecycle {
    prevent_destroy = true
  }
}

# RehearsalDev: what the product needs while it runs on your own machine.
data "aws_ssoadmin_instances" "this" {}

locals {
  sso_instance_arn  = tolist(data.aws_ssoadmin_instances.this.arns)[0]
  identity_store_id = tolist(data.aws_ssoadmin_instances.this.identity_store_ids)[0]
}

data "aws_identitystore_user" "me" {
  identity_store_id = local.identity_store_id

  alternate_identifier {
    unique_attribute {
      attribute_path  = "UserName"
      attribute_value = var.sso_user_name
    }
  }
}

resource "aws_ssoadmin_permission_set" "dev" {
  name             = "RehearsalDev"
  description      = "Runs Migration Rehearsal on a laptop. Not for Terraform."
  instance_arn     = local.sso_instance_arn
  session_duration = "PT8H"
}

data "aws_iam_policy_document" "dev" {
  statement {
    sid = "OwnSecrets"
    actions = [
      "secretsmanager:DescribeSecret",
      "secretsmanager:GetSecretValue",
      "secretsmanager:PutSecretValue",
    ]
    resources = [aws_secretsmanager_secret.app.arn, aws_secretsmanager_secret.ci.arn]
  }

  statement {
    sid       = "ListBackups"
    actions   = ["s3:ListBucketVersions"]
    resources = [aws_s3_bucket.backups.arn]
  }

  statement {
    sid       = "AddAndReadBackups"
    actions   = ["s3:PutObject", "s3:GetObjectVersion"]
    resources = ["${aws_s3_bucket.backups.arn}/rehearsal.dump"]
  }

  statement {
    sid       = "SendEmail"
    actions   = ["ses:SendEmail"]
    resources = ["arn:aws:ses:${var.region}:${var.account_id}:identity/*"]

    condition {
      test     = "StringEquals"
      variable = "ses:FromAddress"
      values   = [var.sender]
    }
  }
}

resource "aws_ssoadmin_permission_set_inline_policy" "dev" {
  instance_arn       = local.sso_instance_arn
  permission_set_arn = aws_ssoadmin_permission_set.dev.arn
  inline_policy      = data.aws_iam_policy_document.dev.json
}

resource "aws_ssoadmin_account_assignment" "dev" {
  instance_arn       = local.sso_instance_arn
  permission_set_arn = aws_ssoadmin_permission_set.dev.arn
  principal_id       = data.aws_identitystore_user.me.user_id
  principal_type     = "USER"
  target_id          = var.account_id
  target_type        = "AWS_ACCOUNT"
}
