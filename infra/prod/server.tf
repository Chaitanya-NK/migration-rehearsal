# The server. It has a small network of its own, which costs nothing.
resource "aws_vpc" "main" {
  cidr_block           = "10.20.0.0/24"
  enable_dns_hostnames = true
  tags                 = { Name = "rehearsal-prod" }
}

resource "aws_internet_gateway" "main" {
  vpc_id = aws_vpc.main.id
  tags   = { Name = "rehearsal-prod" }
}

resource "aws_subnet" "main" {
  vpc_id            = aws_vpc.main.id
  cidr_block        = "10.20.0.0/26"
  availability_zone = "${var.region}a"
  tags              = { Name = "rehearsal-prod" }
}

resource "aws_route_table" "main" {
  vpc_id = aws_vpc.main.id
  tags   = { Name = "rehearsal-prod" }

  route {
    cidr_block = "0.0.0.0/0"
    gateway_id = aws_internet_gateway.main.id
  }
}

resource "aws_route_table_association" "main" {
  subnet_id      = aws_subnet.main.id
  route_table_id = aws_route_table.main.id
}

resource "aws_security_group" "server" {
  name        = "rehearsal-server"
  description = "What may reach the server"
  vpc_id      = aws_vpc.main.id
  tags        = { Name = "rehearsal-prod" }
}

# SSH accepts only the keys in var.ssh_keys, and no passwords. It is open to all
# addresses, because the one of a laptop changes all the time.
resource "aws_vpc_security_group_ingress_rule" "server" {
  for_each = { ssh = 22, http = 80, https = 443 }

  security_group_id = aws_security_group.server.id
  description       = each.key
  ip_protocol       = "tcp"
  from_port         = each.value
  to_port           = each.value
  cidr_ipv4         = "0.0.0.0/0"
}

resource "aws_vpc_security_group_egress_rule" "server" {
  security_group_id = aws_security_group.server.id
  description       = "everything"
  ip_protocol       = "-1"
  cidr_ipv4         = "0.0.0.0/0"
}

# Ubuntu 24.04, from Canonical.
data "aws_ami" "ubuntu" {
  owners      = ["099720109477"]
  most_recent = true

  filter {
    name   = "name"
    values = ["ubuntu/images/hvm-ssd-gp3/ubuntu-noble-24.04-arm64-server-*"]
  }
}

resource "aws_iam_instance_profile" "server" {
  name = "rehearsal-prod"
  role = aws_iam_role.server.name
}

resource "aws_instance" "server" {
  ami                     = data.aws_ami.ubuntu.id
  instance_type           = var.instance_type
  subnet_id               = aws_subnet.main.id
  vpc_security_group_ids  = [aws_security_group.server.id]
  iam_instance_profile    = aws_iam_instance_profile.server.name
  disable_api_termination = true
  tags                    = { Name = "rehearsal-prod" }
  volume_tags             = { Name = "rehearsal-prod", Project = "migration-rehearsal" }

  user_data = join("\n", ["#cloud-config", yamlencode({
    hostname            = "rehearsal"
    ssh_authorized_keys = var.ssh_keys
    ssh_pwauth          = false
  })])

  # "unlimited" could cost extra when the server is busy for hours.
  credit_specification {
    cpu_credits = "standard"
  }

  root_block_device {
    volume_type = "gp3"
    volume_size = 20
    encrypted   = true
  }

  # The containers ask here for the access of the server, and they are one hop away.
  metadata_options {
    http_tokens                 = "required"
    http_put_response_hop_limit = 2
  }

  # A newer image or another key must not replace the server, because its disk holds the
  # database.
  lifecycle {
    ignore_changes = [ami, user_data]
  }
}

# The address stays the same when the server stops and starts again.
resource "aws_eip" "server" {
  domain     = "vpc"
  tags       = { Name = "rehearsal-prod" }
  depends_on = [aws_internet_gateway.main]
}

resource "aws_eip_association" "server" {
  allocation_id = aws_eip.server.id
  instance_id   = aws_instance.server.id
}

# An email when the bill of the account grows. The first two budgets are free.
resource "aws_budgets_budget" "monthly" {
  name         = "rehearsal-monthly"
  budget_type  = "COST"
  limit_amount = var.monthly_budget
  limit_unit   = "USD"
  time_unit    = "MONTHLY"

  dynamic "notification" {
    for_each = { ACTUAL = 60, FORECASTED = 100 }

    content {
      comparison_operator        = "GREATER_THAN"
      notification_type          = notification.key
      threshold                  = notification.value
      threshold_type             = "PERCENTAGE"
      subscriber_email_addresses = [var.alert_email]
    }
  }
}
