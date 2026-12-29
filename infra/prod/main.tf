# The secrets of production. Terraform makes the secret but never sees its value,
# because everything that it knows ends up in the state.
resource "aws_secretsmanager_secret" "app" {
  name        = "rehearsal/prod"
  description = "Migration Rehearsal in production: the database, the GitHub App and the registry."

  lifecycle {
    prevent_destroy = true
  }
}

# The server gets its access from this role. There is no user and no key that somebody
# could steal.
data "aws_iam_policy_document" "server_trust" {
  statement {
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["ec2.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "server" {
  name               = "rehearsal-prod"
  description        = "What the production server may do."
  assume_role_policy = data.aws_iam_policy_document.server_trust.json
}

data "aws_iam_policy_document" "server" {
  statement {
    sid       = "ReadSecret"
    actions   = ["secretsmanager:DescribeSecret", "secretsmanager:GetSecretValue"]
    resources = [aws_secretsmanager_secret.app.arn]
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

  # A session that somebody copies from the server is of no use elsewhere. The second
  # condition leaves out calls that AWS makes for us, such as those to open the secret.
  statement {
    sid       = "OnlyFromTheServer"
    effect    = "Deny"
    actions   = ["*"]
    resources = ["*"]

    condition {
      test     = "NotIpAddress"
      variable = "aws:SourceIp"
      values   = ["${aws_eip.server.public_ip}/32"]
    }

    condition {
      test     = "Bool"
      variable = "aws:ViaAWSService"
      values   = ["false"]
    }
  }
}

resource "aws_iam_role_policy" "server" {
  name   = "server"
  role   = aws_iam_role.server.id
  policy = data.aws_iam_policy_document.server.json
}
