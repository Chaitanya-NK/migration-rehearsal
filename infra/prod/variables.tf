variable "region" {
  description = "Where everything lives."
  type        = string
  default     = "ap-south-1"
}

variable "account_id" {
  description = "The only AWS account that this may touch."
  type        = string
  default     = "940482445599"
}

variable "sender" {
  description = "The only address that may send email. Atrium has verified its domain in SES."
  type        = string
  default     = "rehearsal@chaitanya-nk.com"
}

variable "instance_type" {
  description = "The size of the server. t4g.small is free until 31 December 2027, for 750 hours a month."
  type        = string
  default     = "t4g.small"
}

variable "ssh_keys" {
  description = "The public keys that may log in to the server: yours, and the one of Jenkins."
  type        = list(string)

  validation {
    condition     = length(var.ssh_keys) > 0 && alltrue([for key in var.ssh_keys : startswith(key, "ssh-ed25519 ")])
    error_message = "Give public keys that start with ssh-ed25519."
  }
}

variable "alert_email" {
  description = "Who hears about it when the AWS bill grows."
  type        = string

  validation {
    condition     = can(regex("^[^@ ]+@[^@ ]+$", var.alert_email))
    error_message = "Give one email address."
  }
}

variable "monthly_budget" {
  description = "In US dollars, for the whole account (this server and Tracklane's, about $33). It only sends emails, and stops nothing."
  type        = number
  default     = 35
}
